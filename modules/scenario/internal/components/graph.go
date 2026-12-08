package components

import (
	"encoding/json"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"system1/scenario/internal/expressions"
)

type Block struct {
	Type     string          `json:"type"`
	Metadata json.RawMessage `json:"metadata"`
	Scope    string          `json:"scope,omitempty"`
	Name     string          `json:"name,omitempty"`
}
type Graph map[string]Block
type Node struct {
	ID       string
	Type     string
	Metadata map[string]any
}
type Setting struct {
	Title, Block, Field string
	Default             json.RawMessage
}
type Definition struct {
	Name, Title, Description, Entry string
	Version                         int
	Inputs                          map[string]string
	Outputs                         map[string]Output
	Settings                        map[string]Setting
	Ports                           []string
	Blocks                          []Node
}
type Instance struct {
	Definition     Definition
	Settings, Args map[string]any
	On             map[string]string
}
type Frame struct{ Args, Config, Local map[string]any }
type Output struct {
	Type string `json:"type"`
	From string `json:"from"`
}

func (o *Output) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '"' {
		o.Type = "any"
		return json.Unmarshal(data, &o.From)
	}
	type output Output
	return json.Unmarshal(data, (*output)(o))
}

type Call struct {
	Next, Owner  string
	Args, Config map[string]any
	Inputs       map[string]string
	Outputs      map[string]Output
}

func IsInstance(kind string, meta json.RawMessage) bool {
	if kind == "component" {
		return true
	}
	var m struct{ Definition *struct{ Name string } }
	return json.Unmarshal(meta, &m) == nil && m.Definition != nil && m.Definition.Name == kind
}
func Encode(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

func Expand(g Graph, validate func(string, Block) error) (Graph, error) {
	result := make(Graph, len(g))
	for id, b := range g {
		if err := expand(result, id, b, 0, validate); err != nil {
			return nil, fmt.Errorf("%s: %w", id, err)
		}
	}
	return result, nil
}
func expand(out Graph, id string, b Block, depth int, validate func(string, Block) error) error {
	if _, ok := out[id]; ok {
		return fmt.Errorf("duplicate expanded id %q", id)
	}
	if depth > 16 || len(out) >= 10000 {
		return fmt.Errorf("component graph limit exceeded")
	}
	if validate != nil {
		if err := validate(id, b); err != nil {
			return err
		}
	}
	if b.Type == "send_message" {
		var m map[string]any
		if err := json.Unmarshal(b.Metadata, &m); err != nil {
			return err
		}
		if m["syntaxVersion"] == nil {
			m["syntaxVersion"] = 2
			b.Metadata = Encode(m)
		}
	}
	if !IsInstance(b.Type, b.Metadata) {
		out[id] = b
		return nil
	}
	var c Instance
	if err := json.Unmarshal(b.Metadata, &c); err != nil {
		return err
	}
	d := c.Definition
	if d.Name == "" || d.Version < 1 {
		return fmt.Errorf("missing component identity")
	}
	targets := map[string]string{}
	for _, n := range d.Blocks {
		if n.ID == "" || strings.HasPrefix(n.ID, "@") || strings.Contains(n.ID, "/") || targets[n.ID] != "" {
			return fmt.Errorf("invalid or duplicate internal id %q", n.ID)
		}
		targets[n.ID] = id + "/" + n.ID
	}
	if targets[d.Entry] == "" {
		return fmt.Errorf("unknown component entry %q", d.Entry)
	}
	for _, port := range d.Ports {
		if port == "" || strings.Contains(port, "/") {
			return fmt.Errorf("invalid port %q", port)
		}
		targets["@"+port] = id + "/@" + port
	}
	for port := range c.On {
		if targets["@"+port] == "" {
			return fmt.Errorf("unknown port %q", port)
		}
	}
	for key := range c.Settings {
		if _, ok := d.Settings[key]; !ok {
			return fmt.Errorf("unknown setting %q", key)
		}
	}
	for key := range d.Inputs {
		if _, ok := c.Args[key]; !ok {
			return fmt.Errorf("missing argument %q", key)
		}
	}
	for key, v := range c.Args {
		if _, ok := d.Inputs[key]; !ok {
			return fmt.Errorf("unknown argument %q", key)
		}
		if err := expressions.CheckType(v, d.Inputs[key]); err != nil {
			return err
		}
	}
	for _, v := range d.Outputs {
		if err := expressions.CheckType(v.From, v.Type); err != nil {
			return err
		}
	}
	config := map[string]any{}
	bindings := map[string]bool{}
	for key, setting := range d.Settings {
		v, ok := c.Settings[key]
		if !ok {
			if setting.Default == nil {
				return fmt.Errorf("missing setting %s", key)
			}
			if err := json.Unmarshal(setting.Default, &v); err != nil {
				return err
			}
		}
		config[key] = v
		binding := setting.Block + "\x00" + setting.Field
		for previous := range bindings {
			if strings.HasPrefix(previous, binding+"/") || strings.HasPrefix(binding, previous+"/") {
				return fmt.Errorf("overlapping setting targets on %s", setting.Block)
			}
		}
		if bindings[binding] || targets[setting.Block] == "" {
			return fmt.Errorf("invalid binding %s", binding)
		}
		bindings[binding] = true
		for _, n := range d.Blocks {
			if n.ID == setting.Block {
				if err := bind(n.Metadata, setting.Field, v); err != nil {
					return fmt.Errorf("setting %s: %w", key, err)
				}
			}
		}
	}
	out[id] = Block{Type: "$enter", Scope: b.Scope, Name: b.Name, Metadata: Encode(Call{Next: targets[d.Entry], Args: c.Args, Config: config, Inputs: d.Inputs})}
	for _, n := range d.Blocks {
		if n.Metadata["scope"] == "entry" {
			return fmt.Errorf("external entry inside component")
		}
		if v, ok := n.Metadata["resetAfterReceive"].(bool); ok && !v {
			return fmt.Errorf("component waits must finish on receipt")
		}
		switch {
		case IsInstance(n.Type, Encode(n.Metadata)):
			var nested Instance
			if err := json.Unmarshal(Encode(n.Metadata), &nested); err != nil {
				return err
			}
			for _, port := range nested.Definition.Ports {
				if nested.On[port] == "" {
					return fmt.Errorf("%s: connect nested port %s to a block or return port", n.ID, port)
				}
			}
		case n.Type == "http" || n.Type == "poll_http":
			on, _ := n.Metadata["on"].(map[string]any)
			if next, _ := on["success"].(string); next == "" {
				return fmt.Errorf("%s: connect on.success to a block or return port", n.ID)
			}
		case n.Type != "condition" && n.Type != "wait_payment" && n.Type != "handoff_support":
			if next, _ := n.Metadata["next"].(string); next == "" {
				return fmt.Errorf("%s: connect next to a block or return port", n.ID)
			}
		}
		err := VisitTargets(n.Metadata, func(target string) (string, error) {
			mapped, ok := targets[target]
			if !ok {
				return "", fmt.Errorf("unknown target %q inside %s", target, n.ID)
			}
			return mapped, nil
		})
		if err != nil {
			return err
		}
		inner := Block{Type: n.Type, Metadata: Encode(n.Metadata), Scope: id, Name: n.ID}
		if err := expand(out, targets[n.ID], inner, depth+1, validate); err != nil {
			return fmt.Errorf("%s: %w", n.ID, err)
		}
	}
	for _, port := range d.Ports {
		if len(out) >= 10000 {
			return fmt.Errorf("component graph limit exceeded")
		}
		target := targets["@"+port]
		if _, exists := out[target]; exists {
			return fmt.Errorf("duplicate port %s", port)
		}
		out[target] = Block{Type: "$return", Scope: id, Metadata: Encode(Call{Owner: id, Next: c.On[port], Outputs: d.Outputs})}
	}
	return nil
}

func bind(root map[string]any, p string, value any) error {
	if !strings.HasPrefix(p, "/") {
		return fmt.Errorf("expected JSON pointer")
	}
	parts := strings.Split(p[1:], "/")
	var at any = root
	for i, part := range parts {
		part = strings.ReplaceAll(strings.ReplaceAll(part, "~1", "/"), "~0", "~")
		switch node := at.(type) {
		case map[string]any:
			if i == len(parts)-1 {
				node[part] = value
				return nil
			}
			at = node[part]
		case []any:
			idx, err := strconv.Atoi(part)
			if err != nil || idx < 0 || idx >= len(node) {
				return fmt.Errorf("invalid index in %s", p)
			}
			if i == len(parts)-1 {
				node[idx] = value
				return nil
			}
			at = node[idx]
		default:
			return fmt.Errorf("invalid pointer %s", p)
		}
	}
	return nil
}

func VisitTargets(meta map[string]any, visit func(string) (string, error)) error {
	update := func(m map[string]any, k string) error {
		v, ok := m[k].(string)
		if !ok {
			return nil
		}
		target, err := visit(v)
		if err == nil {
			m[k] = target
		}
		return err
	}
	for _, key := range []string{"next", "default", "onError", "onSucceeded", "onCanceled", "conflict", "invalid"} {
		if err := update(meta, key); err != nil {
			return err
		}
	}
	if cases, ok := meta["cases"].([]any); ok {
		for _, c := range cases {
			m, _ := c.(map[string]any)
			if err := update(m, "next"); err != nil {
				return err
			}
		}
	}
	if ports, ok := meta["on"].(map[string]any); ok {
		for k := range maps.Keys(ports) {
			if err := update(ports, k); err != nil {
				return err
			}
		}
	}
	return nil
}
