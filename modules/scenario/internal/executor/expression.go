package executor

import (
	"encoding/json"
	"fmt"
	"strings"

	"system1/scenario/internal/components"
	"system1/scenario/internal/expressions"
)

func (r *run) evaluate(v any, text string, extra map[string]any) (any, error) {
	if _, ok := v.(string); !ok {
		return v, nil
	}
	vars := r.bindings(text)
	for k, v := range extra {
		vars[k] = expressions.Numbers(v)
	}
	return expressions.Eval(v, vars)
}
func (r *run) bindings(text string) map[string]any {
	scope := r.Graph[r.BlockID].Scope
	steps := map[string]any{}
	for key, result := range r.Data.Results {
		b := r.Graph[key]
		if b.Scope == scope {
			name := b.Name
			if name == "" {
				name = key
			}
			steps[name] = map[string]any{"result": result}
		}
	}
	frame := r.Data.Frames[scope]
	ctx := map[string]any{"input": r.Variables.Input, "state": r.Variables.State, "steps": steps, "event": map[string]any{"text": text}, "args": frame.Args, "config": frame.Config, "local": frame.Local}
	return expressions.Numbers(ctx).(map[string]any)
}
func (r *run) predicate(src, text string, extra map[string]any) (bool, error) {
	v, err := r.evaluate(src, text, extra)
	if err != nil {
		return false, err
	}
	b, ok := v.(bool)
	if !ok {
		return false, fmt.Errorf("expected boolean result from %q", src)
	}
	return b, nil
}
func (r *run) component(id, kind, text string) (string, error) {
	var c components.Call
	if err := json.Unmarshal(r.Graph[id].Metadata, &c); err != nil {
		return "", err
	}
	values := map[string]any{}
	if kind == "$enter" {
		for k, v := range c.Args {
			x, err := r.evaluate(v, text, nil)
			if err != nil {
				return "", err
			}
			if !matchesType(c.Inputs[k], x) {
				return "", fmt.Errorf("argument %s must be %s", k, c.Inputs[k])
			}
			values[k] = x
		}
		if r.Data.Frames == nil {
			r.Data.Frames = map[string]components.Frame{}
		}
		for key := range r.Data.Results {
			if r.Graph[key].Scope == id {
				delete(r.Data.Results, key)
			}
		}
		delete(r.Data.Results, id)
		delete(r.Data.PresetPorts, id)
		r.Data.Frames[id] = components.Frame{Args: values, Config: c.Config, Local: map[string]any{}}
	} else {
		for k, v := range c.Outputs {
			x, err := r.evaluate(v.From, text, nil)
			if err != nil {
				return "", err
			}
			if !matchesType(v.Type, x) {
				return "", fmt.Errorf("output %s must be %s", k, v.Type)
			}
			values[k] = x
		}
		r.Data.Results[c.Owner] = values
		if r.Graph[c.Owner].Preset != "" {
			if r.Data.PresetPorts == nil {
				r.Data.PresetPorts = map[string]string{}
			}
			r.Data.PresetPorts[c.Owner] = strings.TrimPrefix(id, c.Owner+"/@")
		}
		delete(r.Data.Frames, c.Owner)
	}
	return c.Next, nil
}
func matchesType(t string, v any) bool {
	switch t {
	case "any":
		return true
	case "string":
		_, ok := v.(string)
		return ok
	case "number":
		_, ok := v.(float64)
		return ok
	case "bool":
		_, ok := v.(bool)
		return ok
	case "list":
		_, ok := v.([]any)
		return ok
	case "object":
		_, ok := v.(map[string]any)
		return ok
	}
	return false
}
