package httpx

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/require"
)

func queryContext(target string) echo.Context {
	return echo.New().NewContext(httptest.NewRequest(http.MethodGet, target, nil), httptest.NewRecorder())
}

func TestQueryInt(t *testing.T) {
	for _, tc := range []struct {
		target string
		want   int32
	}{
		{"/", 20},
		{"/?size=", 20},
		{"/?size=1", 1},
		{"/?size=100", 100},
	} {
		t.Run(tc.target, func(t *testing.T) {
			got, err := QueryInt(queryContext(tc.target), "size", 20, 1, 100)

			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestQueryIntInvalid(t *testing.T) {
	for _, target := range []string{"/?size=0", "/?size=101", "/?size=abc", "/?size=1.5", "/?size=99999999999"} {
		t.Run(target, func(t *testing.T) {
			_, err := QueryInt(queryContext(target), "size", 20, 1, 100)

			require.EqualError(t, err, "size must be an integer from 1 to 100")
		})
	}
}
