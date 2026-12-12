package expressions

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strings"
	"sync"

	"github.com/google/cel-go/cel"
	"github.com/google/cel-go/ext"
	"google.golang.org/protobuf/types/known/structpb"
)

var environment = sync.OnceValues(func() (*cel.Env, error) {
	options := []cel.EnvOption{
		cel.OptionalTypes(),
		cel.ParserExpressionSizeLimit(8192),
		cel.ParserRecursionLimit(64),
		ext.Strings(),
		ext.Lists(),
		ext.Math(),
		ext.Encoders(),
		ext.Bindings(),
		ext.Sets(),
	}
	for _, name := range []string{"input", "state", "dialog", "event", "steps", "args", "config", "local", "response"} {
		options = append(options, cel.Variable(name, cel.MapType(cel.StringType, cel.DynType)))
	}
	for _, name := range []string{"it", "value"} {
		options = append(options, cel.Variable(name, cel.DynType))
	}
	return cel.NewEnv(options...)
})

type compiled struct {
	program cel.Program
	typ     *cel.Type
}

var cache = struct {
	sync.Mutex
	entries map[string]compiled
}{entries: map[string]compiled{}}

func compile(source string) (compiled, error) {
	cache.Lock()
	defer cache.Unlock()
	if item, ok := cache.entries[source]; ok {
		return item, nil
	}
	env, err := environment()
	if err != nil {
		return compiled{}, err
	}
	ast, issues := env.Compile(source)
	if issues.Err() != nil {
		return compiled{}, issues.Err()
	}
	prog, err := env.Program(ast, cel.CostLimit(50000))
	if err != nil {
		return compiled{}, err
	}
	item := compiled{prog, ast.OutputType()}
	if len(cache.entries) >= 1024 {
		clear(cache.entries)
	}
	cache.entries[source] = item
	return item, nil
}

func Check(v any, predicate bool) error {
	source, ok := v.(string)
	if !ok {
		if predicate {
			return fmt.Errorf("predicate must be a CEL expression")
		}
		return nil
	}
	item, err := compile(source)
	if err != nil {
		return err
	}
	if predicate && item.typ != cel.BoolType && item.typ != cel.DynType {
		return fmt.Errorf("expected bool, got %s", item.typ)
	}
	return nil
}

func CheckType(v any, expected string) error {
	if expected == "any" {
		return Check(v, false)
	}
	var kind cel.Kind
	switch x := v.(type) {
	case string:
		item, err := compile(x)
		if err != nil {
			return err
		}
		kind = item.typ.Kind()
	case float64:
		kind = cel.DoubleKind
	case bool:
		kind = cel.BoolKind
	case nil:
		kind = cel.NullTypeKind
	}
	if kind == cel.DynKind {
		return nil
	}
	compatible := map[string][]cel.Kind{"number": {cel.DoubleKind, cel.IntKind, cel.UintKind}, "string": {cel.StringKind}, "object": {cel.MapKind}, "bool": {cel.BoolKind}, "list": {cel.ListKind}}
	for _, k := range compatible[expected] {
		if k == kind {
			return nil
		}
	}
	return fmt.Errorf("expression must return %s", expected)
}

// JSON numbers arrive as float64. Expose integral JSON values as CEL ints so
// counters can be compared and added to integer literals in the expression.
func Numbers(v any) any {
	switch x := v.(type) {
	case float64:
		if math.Abs(x) <= 9007199254740991 && math.Trunc(x) == x {
			return int64(x)
		}
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, v := range x {
			out[k] = Numbers(v)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, v := range x {
			out[i] = Numbers(v)
		}
		return out
	}
	return v
}

func Eval(v any, vars map[string]any) (any, error) {
	source, ok := v.(string)
	if !ok {
		return v, nil
	}
	item, err := compile(source)
	if err != nil {
		return nil, err
	}
	result, _, err := item.program.Eval(vars)
	if err != nil {
		return nil, err
	}
	native, err := result.ConvertToNative(reflect.TypeOf((*structpb.Value)(nil)))
	if err != nil {
		return nil, err
	}
	out := native.(*structpb.Value).AsInterface()
	if _, err = json.Marshal(out); err != nil {
		return nil, err
	}
	return out, nil
}

func Template(s string, eval func(string) (any, error)) (string, error) {
	var out strings.Builder
	for {
		start := strings.Index(s, "{{")
		if start < 0 {
			out.WriteString(s)
			return out.String(), nil
		}
		out.WriteString(s[:start])
		s = s[start+2:]
		depth := 0
		var quote byte
		end := -1
		for i := 0; i < len(s); i++ {
			c := s[i]
			if quote != 0 {
				if c == '\\' {
					i++
				} else if c == quote {
					quote = 0
				}
				continue
			}
			if c == '"' || c == '\'' {
				quote = c
				continue
			}
			if c == '{' {
				depth++
			}
			if c == '}' {
				if depth > 0 {
					depth--
				} else if i+1 < len(s) && s[i+1] == '}' {
					end = i
					break
				}
			}
		}
		if end < 0 {
			return "", fmt.Errorf("unclosed template expression")
		}
		v, err := eval(s[:end])
		if err != nil {
			return "", err
		}
		if v != nil {
			if text, ok := v.(string); ok {
				out.WriteString(text)
			} else {
				b, err := json.Marshal(v)
				if err != nil {
					return "", err
				}
				out.Write(b)
			}
		}
		s = s[end+2:]
	}
}
