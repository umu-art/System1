package sales

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestSalesHTTPRoute(t *testing.T) {
	data, err := os.ReadFile("../../../../iac/kubernetes/s1-sales/httproute.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var route struct {
		Spec struct {
			Rules []struct {
				Matches []struct {
					Method string
					Path   struct{ Type, Value string }
				}
				Backends []struct{ Name string } `yaml:"backendRefs"`
			}
		}
	}
	if err := yaml.Unmarshal(data, &route); err != nil {
		t.Fatal(err)
	}
	rules := route.Spec.Rules
	if len(rules) != 1 || len(rules[0].Matches) != 1 || len(rules[0].Backends) != 1 {
		t.Fatal("expected a single public prefix for s1-sales")
	}
	m := rules[0].Matches[0]
	if m.Method != "" || m.Path.Type != "PathPrefix" || m.Path.Value != "/api/sales" || rules[0].Backends[0].Name != "s1-sales" {
		t.Fatalf("expected /api/sales to route all methods to s1-sales, got %+v", rules[0])
	}
}

func TestSalesPostRoutes(t *testing.T) {
	e := (&Server{}).Routes()
	for _, tc := range []struct {
		path string
		want int
	}{
		{"/api/sales/payments", http.StatusMethodNotAllowed},
		{"/api/sales/internal/test-payments", http.StatusNotFound},
		{"/api/sales/internal/reconcile", http.StatusNotFound},
		{"/internal/sales/payments", http.StatusUnauthorized},
		{"/internal/sales/test-payments", http.StatusUnauthorized},
		{"/internal/sales/reconcile", http.StatusUnauthorized},
		{"/api/sales/payments/11111111-1111-4111-8111-111111111111/refunds", http.StatusUnauthorized},
	} {
		w := httptest.NewRecorder()
		e.ServeHTTP(w, httptest.NewRequest(http.MethodPost, tc.path, nil))
		if w.Code != tc.want {
			t.Errorf("POST %s without credentials: got %d, want %d", tc.path, w.Code, tc.want)
		}
	}
}
