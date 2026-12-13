package expressions

import "fmt"

func Validate(kind string, m map[string]any) error {
	check := func(field string, v any, pred bool) error {
		if err := Check(v, pred); err != nil {
			return fmt.Errorf("%s: %w", field, err)
		}
		return nil
	}
	switch kind {
	case "set":
		if v, ok := m["expect"]; ok {
			if err := check("expect", v, true); err != nil {
				return err
			}
		}
		rows, _ := m["assign"].([]any)
		for i, raw := range rows {
			row, _ := raw.(map[string]any)
			for _, k := range []string{"value", "when", "match", "update", "min", "max"} {
				if v, ok := row[k]; ok {
					op, _ := row["op"].(string)
					expected := "any"
					switch {
					case k == "min" || k == "max" || k == "value" && (op == "increment" || op == "decrement"):
						expected = "number"
					case k == "when" || k == "match":
						expected = "bool"
					case k == "value" && (op == "merge" || op == "upsert_by"):
						expected = "object"
					}
					if err := CheckType(v, expected); err != nil {
						return fmt.Errorf("assign[%d].%s: %w", i, k, err)
					}
				}
			}
		}
	case "condition":
		rows, _ := m["cases"].([]any)
		for i, raw := range rows {
			row, _ := raw.(map[string]any)
			if v, ok := row["expr"]; ok {
				if err := check(fmt.Sprintf("cases[%d].expr", i), v, true); err != nil {
					return err
				}
			}
		}
	case "http":
		return validateHTTPRequest(m)
	case "poll_http":
		request, _ := m["request"].(map[string]any)
		if err := validateHTTPRequest(request); err != nil {
			return fmt.Errorf("request: %w", err)
		}
		for _, field := range []string{"success_when", "failure_when"} {
			if v, ok := m[field]; ok {
				if err := check(field, v, true); err != nil {
					return err
				}
			}
		}
	case "send_message":
		if m["syntaxVersion"] != float64(1) {
			if s, ok := m["text"].(string); ok {
				_, err := Template(s, func(src string) (any, error) { return nil, Check(src, false) })
				return err
			}
		}
	}
	return nil
}

func validateHTTPRequest(m map[string]any) error {
	response, _ := m["response"].(map[string]any)
	files, _ := response["files"].([]any)
	for i, raw := range files {
		rule, _ := raw.(map[string]any)
		if err := Check(rule["source"], false); err != nil {
			return fmt.Errorf("response.files[%d].source: %w", i, err)
		}
	}
	for _, field := range []string{"path_params", "query", "headers", "body"} {
		resolve := func(string) (string, error) { return "", nil }
		if field == "path_params" {
			resolve = nil
		}
		_, err := BindHTTP(m[field], func(source string) (any, error) {
			return nil, Check(source, false)
		}, resolve)
		if err != nil {
			return fmt.Errorf("%s: %w", field, err)
		}
	}
	return nil
}
