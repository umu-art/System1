package executor

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
)

func TestAtomicSetCEL(t *testing.T) {
	r := newRun("run", "wf", "set", graph{})
	apply := func(raw string) string {
		t.Helper()
		var p parameters
		if err := json.Unmarshal([]byte(raw), &p); err != nil {
			t.Fatal(err)
		}
		next, err := r.changeVariables("set", p, "")
		if err != nil {
			t.Fatal(err)
		}
		return next
	}
	apply(`{"assign":[{"var":"state.cart","op":"upsert_by","key":"sku","value":"{'sku':'abc','qty':2}"},{"var":"state.cart","op":"upsert_by","key":"sku","value":"{'sku':'abc','qty':1}","update":"{'sku': it.sku, 'qty': it.qty + value.qty}"},{"var":"state.summary","op":"set","value":"state.cart[0].sku + ': ' + string(state.cart[0].qty)"},{"var":"state.count","op":"increment","value":"size(state.cart)"}]}`)
	if r.Variables.State["summary"] != "abc: 3" || r.Variables.State["count"] != 1.0 {
		t.Fatalf("ordered set: %#v", r.Variables)
	}
	if n := apply(`{"expect":"state.count > 9","assign":[{"var":"state.count","op":"unset"}],"conflict":"retry"}`); n != "retry" {
		t.Fatal(n)
	}
	if n := apply(`{"assign":[{"var":"state.cart","op":"clear"},{"var":"state.count","op":"decrement","value":5,"min":0}],"invalid":"rollback"}`); n != "rollback" {
		t.Fatal(n)
	}
	if len(r.Variables.State["cart"].([]any)) != 1 || r.Variables.State["count"] != 1.0 {
		t.Fatalf("partial commit: %#v", r.Variables.State)
	}
	apply(`{"assign":[{"var":"state.labels","op":"set","value":"['b']"},{"var":"state.labels","op":"prepend","value":"'a'"},{"var":"state.labels","op":"append","value":"'c'","max_items":2},{"var":"state.labels","op":"update_where","match":"it == 'c'","update":"it + '!'"},{"var":"state.labels","op":"remove_where","match":"it == 'b'"},{"var":"state.flag","op":"toggle"},{"var":"state.data","op":"merge","value":"{'hello':true}","when":"state.flag"},{"var":"state.data.hello","op":"unset"},{"var":"state.data","op":"set_if_empty","value":"{'replaced':true}"}]}`)
	if !reflect.DeepEqual(r.Variables.State["labels"], []any{"c!"}) || !reflect.DeepEqual(r.Variables.State["data"], map[string]any{"replaced": true}) {
		t.Fatalf("collections: %#v", r.Variables.State)
	}
}

func TestSupportStubFailsWithoutHandler(t *testing.T) {
	r := newRun("run", "wf", "transfer", graph{"transfer": {Type: "handoff_support", Metadata: json.RawMessage(`{}`)}})
	r.advance(context.Background(), "")
	if r.Status != failed || r.Data.Error == "" {
		t.Fatalf("stub reported success: %+v", r)
	}
}
