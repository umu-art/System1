package app

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestClassicUserIsRejectedFromForeignData(t *testing.T) {
	for _, r := range foreignDataRoutes {
		t.Run(r.method+" "+r.target(), func(t *testing.T) {
			q := &fakeQueries{role: "classic"}
			e, tokens := newTestServer(t, q)
			token, err := tokens.Issue(uuid.New(), "classic")
			require.NoError(t, err)

			rec := sendWithToken(t, e, r.routeRequest, token)

			require.Equal(t, r.want, rec.Code, rec.Body.String())
			require.Empty(t, q.business)
		})
	}
}

func TestListScope(t *testing.T) {
	for _, r := range listRoutes {
		for _, role := range []string{"classic", "admin"} {
			t.Run(role+" "+r.target(), func(t *testing.T) {
				q := &fakeQueries{role: role}
				e, tokens := newTestServer(t, q)
				userID := uuid.New()
				token, err := tokens.Issue(userID, role)
				require.NoError(t, err)

				rec := sendWithToken(t, e, r.routeRequest, token)

				require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
				if role == "admin" {
					require.Equal(t, r.wantQueries(true, uuid.Nil), q.business)
				} else {
					require.Equal(t, r.wantQueries(false, userID), q.business)
				}
			})
		}
	}
}

func TestOwnUserRoutesUseUserFromToken(t *testing.T) {
	for _, r := range ownUserRoutes {
		t.Run(r.method+" "+r.target(), func(t *testing.T) {
			q := &fakeQueries{role: "classic"}
			e, tokens := newTestServer(t, q)
			userID := uuid.New()
			token, err := tokens.Issue(userID, "classic")
			require.NoError(t, err)

			rec := sendWithToken(t, e, r.routeRequest, token)

			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			require.Contains(t, rec.Body.String(), userID.String())
			require.Equal(t, r.wantQueries(userID), q.business)
		})
	}
}
