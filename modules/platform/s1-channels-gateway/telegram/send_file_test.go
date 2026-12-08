package telegram

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSendFile(t *testing.T) {
	c := server(t, http.StatusOK, `{"ok":true,"result":{"message_id":77}}`, func(r *http.Request) {
		require.Equal(t, "/bot"+token+"/sendDocument", r.URL.Path)
		mr, err := r.MultipartReader()
		require.NoError(t, err)
		fields := map[string]string{}
		for {
			p, err := mr.NextPart()
			if err == io.EOF {
				break
			}
			require.NoError(t, err)
			b, err := io.ReadAll(p)
			require.NoError(t, err)
			fields[p.FormName()] = string(b)
			if p.FormName() == "document" {
				require.Equal(t, "price.pdf", p.FileName())
				require.Equal(t, "application/pdf", p.Header.Get("Content-Type"))
			}
		}
		require.Equal(t, map[string]string{"chat_id": "100", "caption": "Прайс", "document": "%PDF"}, fields)
	})

	id, err := c.SendFile(t.Context(), token, 100, OutFile{
		Kind: FileDocument, Name: "price.pdf", MimeType: "application/pdf", Body: strings.NewReader("%PDF"),
	}, "Прайс")

	require.NoError(t, err)
	require.Equal(t, int64(77), id)
}

func TestSendFileUnsupportedKind(t *testing.T) {
	c := server(t, http.StatusOK, `{"ok":true}`, func(*http.Request) { t.Fatal("unexpected request") })

	_, err := c.SendFile(t.Context(), token, 100, OutFile{Kind: "sticker", Body: strings.NewReader("")}, "")

	require.Error(t, err)
}
