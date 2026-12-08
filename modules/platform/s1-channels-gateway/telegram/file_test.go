package telegram

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFileURL(t *testing.T) {
	c := server(t, http.StatusOK, `{"ok":true,"result":{"file_id":"f1","file_path":"photos/file_1.jpg"}}`, func(r *http.Request) {
		require.Equal(t, "/bot"+token+"/getFile", r.URL.Path)
		var params map[string]string
		require.NoError(t, json.NewDecoder(r.Body).Decode(&params))
		require.Equal(t, "f1", params["file_id"])
	})

	link, err := c.FileURL(t.Context(), token, "f1")

	require.NoError(t, err)
	require.Equal(t, c.baseURL+"/file/bot"+token+"/photos/file_1.jpg", link)
}

func TestFileURLError(t *testing.T) {
	c := server(t, http.StatusBadRequest, `{"ok":false,"error_code":400,"description":"Bad Request: file is too big"}`, nil)

	_, err := c.FileURL(t.Context(), token, "f1")

	var te *Error
	require.ErrorAs(t, err, &te)
	require.Equal(t, http.StatusBadRequest, te.Code)
}
