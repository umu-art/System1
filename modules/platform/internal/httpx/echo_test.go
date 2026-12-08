package httpx

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/require"
)

func TestWithoutBodyLimit(t *testing.T) {
	e := New(slog.New(slog.DiscardHandler), WithoutBodyLimit("/big"))
	read := func(c echo.Context) error {
		var buf bytes.Buffer
		if _, err := buf.ReadFrom(c.Request().Body); err != nil {
			return err
		}
		return c.NoContent(http.StatusNoContent)
	}
	e.POST("/big", read)
	e.POST("/small", read)
	body := bytes.Repeat([]byte("x"), 2<<20)

	for path, status := range map[string]int{"/big": http.StatusNoContent, "/small": http.StatusRequestEntityTooLarge} {
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body)))
		require.Equal(t, status, rec.Code, path)
	}
}

func TestWithoutTimeout(t *testing.T) {
	e := New(slog.New(slog.DiscardHandler), WithoutTimeout("/long"))
	deadline := map[string]bool{}
	handle := func(c echo.Context) error {
		_, ok := c.Request().Context().Deadline()
		deadline[c.Path()] = ok
		return c.NoContent(http.StatusNoContent)
	}
	e.GET("/long", handle)
	e.GET("/short", handle)

	for _, path := range []string{"/long", "/short"} {
		e.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))
	}

	require.False(t, deadline["/long"])
	require.True(t, deadline["/short"])
}
