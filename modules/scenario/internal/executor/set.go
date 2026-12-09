package executor

import (
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"strings"

	"system1/scenario/internal/expressions"
)

type assignment struct {
	Var, Op, When, Match, Key, Update string
	Value, Min, Max                   any
	MaxItems                          int `json:"max_items"`
}

func (r *run) changeVariables(id string, p parameters, text string) (string, error) {
	invalid := func(err error) (string, error) {
		if p.Invalid != "" {
			r.Data.Results[id] = map[string]any{"error": err.Error()}
			return p.Invalid, nil
		}
		return "", err
	}
	if p.Expect != "" {
		ok, err := r.predicate(p.Expect, text, nil)
		if err != nil {
			return invalid(err)
		}
		if !ok {
			if p.Conflict == "" {
				return "", fmt.Errorf("set precondition failed")
			}
			return p.Conflict, nil
		}
	}
	// Copy only the maps along written paths. Commit all roots together.
	draft := *r
	draft.Data.Frames = maps.Clone(r.Data.Frames)
	changed := []string{}
	before := map[string]any{}
	for i, row := range p.Assign {
		if row.When != "" {
			ok, err := draft.predicate(row.When, text, nil)
			if err != nil {
				return invalid(fmt.Errorf("assign[%d].when: %w", i, err))
			}
			if !ok {
				continue
			}
		}
		modified, err := draft.applyAssignment(row, text)
		if err != nil {
			return invalid(fmt.Errorf("assign[%d] %s: %w", i, row.Var, err))
		}
		if modified {
			if _, ok := before[row.Var]; !ok {
				changed = append(changed, row.Var)
				before[row.Var], _ = r.read(row.Var, text)
			}
		}
	}
	r.Variables = draft.Variables
	r.Dialog = draft.Dialog
	r.Data.Frames = draft.Data.Frames
	r.Data.Results[id] = map[string]any{"changed": changed, "before": before}
	return p.Next, nil
}
func (r *run) applyAssignment(a assignment, text string) (bool, error) {
	ns, path, ok := strings.Cut(a.Var, ".")
	if !ok || path == "" {
		return false, fmt.Errorf("invalid path")
	}
	var root map[string]any
	scope := r.Graph[r.BlockID].Scope
	switch ns {
	case "state":
		root = r.Variables.State
	case "input":
		root = r.Variables.Input
	case "dialog":
		if r.Recipient.DialogID == "" {
			return false, fmt.Errorf("dialog variables require a dialog")
		}
		root = r.Dialog.values
	case "local":
		if scope == "" {
			return false, fmt.Errorf("local requires component scope")
		}
		root = r.Data.Frames[scope].Local
	default:
		return false, fmt.Errorf("unknown namespace")
	}
	root = maps.Clone(root)
	if root == nil {
		root = map[string]any{}
	}
	target := root
	keys := strings.Split(path, ".")
	for _, k := range keys[:len(keys)-1] {
		var child map[string]any
		if v, ok := target[k]; ok {
			child, ok = v.(map[string]any)
			if !ok {
				return false, fmt.Errorf("path crosses scalar at %s", k)
			}
		}
		child = maps.Clone(child)
		if child == nil {
			child = map[string]any{}
		}
		target[k] = child
		target = child
	}
	k := keys[len(keys)-1]
	old, exists := target[k]
	if a.Op == "set_if_empty" && exists && !emptyValue(old) {
		return false, nil
	}
	if a.Op == "unset" {
		if !exists {
			return false, nil
		}
		delete(target, k)
	} else {
		v, err := r.evaluate(a.Value, text, nil)
		if err != nil {
			return false, err
		}
		v, err = r.operation(a, old, exists, v, text)
		if err != nil {
			return false, err
		}
		if exists && reflect.DeepEqual(old, v) {
			return false, nil
		}
		target[k] = v
	}
	switch ns {
	case "state":
		r.Variables.State = root
	case "input":
		r.Variables.Input = root
	case "dialog":
		r.Dialog.values, r.Dialog.dirty = root, true
	case "local":
		f := r.Data.Frames[scope]
		f.Local = root
		r.Data.Frames[scope] = f
	}
	return true, nil
}
func (r *run) operation(a assignment, old any, exists bool, v any, text string) (any, error) {
	switch a.Op {
	case "set", "set_if_empty":
		return v, nil
	case "toggle":
		if !exists {
			return true, nil
		}
		b, ok := old.(bool)
		if !ok {
			return nil, fmt.Errorf("expected bool")
		}
		return !b, nil
	case "increment", "decrement":
		n, ok := old.(float64)
		delta, valid := v.(float64)
		if exists && !ok || !valid {
			return nil, fmt.Errorf("expected number")
		}
		if a.Op == "decrement" {
			delta = -delta
		}
		n += delta
		if math.IsInf(n, 0) || math.IsNaN(n) {
			return nil, fmt.Errorf("number overflow")
		}
		for k, bound := range map[string]any{"min": a.Min, "max": a.Max} {
			if bound == nil {
				continue
			}
			b, err := r.evaluate(bound, text, nil)
			if err != nil {
				return nil, err
			}
			x, ok := b.(float64)
			if !ok || (k == "min" && n < x) || (k == "max" && n > x) {
				return nil, fmt.Errorf("%s constraint violated", k)
			}
		}
		return n, nil
	case "merge":
		base, ok := old.(map[string]any)
		patch, valid := v.(map[string]any)
		if exists && !ok || !valid {
			return nil, fmt.Errorf("expected object")
		}
		out := map[string]any{}
		maps.Copy(out, base)
		maps.Copy(out, patch)
		return out, nil
	case "clear":
		switch old.(type) {
		case map[string]any:
			return map[string]any{}, nil
		case []any, nil:
			return []any{}, nil
		default:
			return nil, fmt.Errorf("expected list or object")
		}
	}
	list, ok := old.([]any)
	if exists && !ok {
		return nil, fmt.Errorf("expected list")
	}
	switch a.Op {
	case "append":
		out := append(slices.Clone(list), v)
		if a.MaxItems > 0 && len(out) > a.MaxItems {
			out = out[len(out)-a.MaxItems:]
		}
		return out, nil
	case "prepend":
		out := append([]any{v}, list...)
		if a.MaxItems > 0 && len(out) > a.MaxItems {
			out = out[:a.MaxItems]
		}
		return out, nil
	case "upsert_by", "remove_where", "update_where":
		out := make([]any, 0, len(list))
		found := false
		var key any
		if a.Op == "upsert_by" {
			m, _ := v.(map[string]any)
			var exists bool
			key, exists = m[a.Key]
			if !exists {
				return nil, fmt.Errorf("missing key %s", a.Key)
			}
		}
		vars := r.bindings(text)
		vars["value"] = expressions.Numbers(v)
		for _, it := range list {
			vars["it"] = expressions.Numbers(it)
			var match bool
			if a.Op == "upsert_by" {
				m, _ := it.(map[string]any)
				x, ok := m[a.Key]
				match = ok && reflect.DeepEqual(x, key)
			} else {
				var err error
				var result any
				result, err = expressions.Eval(a.Match, vars)
				if err == nil {
					var ok bool
					match, ok = result.(bool)
					if !ok {
						return nil, fmt.Errorf("match must return bool")
					}
				}
				if err != nil {
					return nil, err
				}
			}
			if !match {
				out = append(out, it)
				continue
			}
			if a.Op == "upsert_by" && found {
				return nil, fmt.Errorf("duplicate list key %v", key)
			}
			found = true
			if a.Op == "remove_where" {
				continue
			}
			item := v
			if a.Update != "" {
				var err error
				item, err = expressions.Eval(a.Update, vars)
				if err != nil {
					return nil, err
				}
			}
			out = append(out, item)
		}
		if a.Op == "upsert_by" && !found {
			out = append(out, v)
		}
		return out, nil
	}
	return nil, fmt.Errorf("unknown operation %q", a.Op)
}

func emptyValue(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return x == ""
	case []any:
		return len(x) == 0
	case map[string]any:
		return len(x) == 0
	}
	return false
}
