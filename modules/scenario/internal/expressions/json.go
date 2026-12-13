package expressions

import (
	"fmt"
	"regexp"
	"strings"
)

var credentialName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)

func ValidCredentialName(name string) bool { return credentialName.MatchString(name) }

// BindHTTP only resolves bindings in the configured template. Values returned
// by CEL (including user input) never become credential references.
func BindHTTP(value any, eval func(string) (any, error), resolve func(string) (string, error)) (any, error) {
	switch v := value.(type) {
	case map[string]any:
		if raw, exists := v["$secret"]; exists {
			name, ok := raw.(string)
			prefix, hasPrefix := v["prefix"].(string)
			if resolve == nil || !ok || !ValidCredentialName(name) || len(v) > 2 ||
				(len(v) == 2 && !hasPrefix) || len(prefix) > 64 ||
				strings.ContainsFunc(prefix, func(r rune) bool { return r < ' ' || r > '~' }) {
				return nil, fmt.Errorf("invalid HTTP credential reference")
			}
			secret, err := resolve(name)
			if err != nil {
				return nil, err
			}
			return prefix + secret, nil
		}
		if binding, ok := v["$cel"]; ok {
			source, ok := binding.(string)
			if !ok || len(v) != 1 {
				return nil, fmt.Errorf("a CEL binding must contain only a $cel expression")
			}
			return eval(source)
		}
		result := make(map[string]any, len(v))
		for key, child := range v {
			resolved, err := BindHTTP(child, eval, resolve)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", key, err)
			}
			result[key] = resolved
		}
		return result, nil
	case []any:
		result := make([]any, len(v))
		for i, child := range v {
			resolved, err := BindHTTP(child, eval, resolve)
			if err != nil {
				return nil, fmt.Errorf("[%d]: %w", i, err)
			}
			result[i] = resolved
		}
		return result, nil
	default:
		return value, nil
	}
}
