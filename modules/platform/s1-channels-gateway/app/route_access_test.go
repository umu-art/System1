package app

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"system1/platform/internal/testutil"
)

func TestClassicUserIsRejectedFromForeignData(t *testing.T) {
	e, key := newTestServer(t, &fakeQueries{role: "classic"})
	classicUser := testutil.WithToken(e, testutil.SignToken(t, key, uuid.New()))

	for _, r := range foreignDataRoutes {
		t.Run(r.method+" "+r.target(), func(t *testing.T) {
			rec := testutil.Do(t, classicUser, r.method, r.target(), r.body)

			require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
			require.Contains(t, rec.Body.String(), r.message)
		})
	}
}
