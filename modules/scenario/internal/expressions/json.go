package expressions

import "fmt"

// BindJSON evaluates objects of the form {"$cel":"expression"} anywhere in a JSON value.
func BindJSON(value any, eval func(string) (any, error)) (any, error) {
	switch v := value.(type) {
	case map[string]any:
		if binding, ok := v["$cel"]; ok {
			source, ok := binding.(string)
			if !ok || len(v) != 1 {
				return nil, fmt.Errorf("a CEL binding must contain only a $cel expression")
			}
			return eval(source)
		}
		result := make(map[string]any, len(v))
		for key, child := range v {
			resolved, err := BindJSON(child, eval)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", key, err)
			}
			result[key] = resolved
		}
		return result, nil
	case []any:
		result := make([]any, len(v))
		for i, child := range v {
			resolved, err := BindJSON(child, eval)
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
