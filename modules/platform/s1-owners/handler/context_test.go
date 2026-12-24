package handler_test

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	ownersapi "s1_owners_api/models"
	"system1/platform/internal/testutil"
)

func TestGetContext(t *testing.T) {
	tests := []struct {
		role string
		all  bool
	}{
		{"classic", false},
		{"admin", true},
	}
	for _, tt := range tests {
		t.Run(tt.role, func(t *testing.T) {
			q := &fakeAuth{owner: newAuthOwner(tt.role)}
			e, tokens := setupAuth(t, q)
			// Права считаются по роли из базы, а не из токена.
			token, err := tokens.Issue(q.owner.ID, "classic")
			require.NoError(t, err)

			rec := doWithToken(t, e, contextPath, token)

			require.Equal(t, http.StatusOK, rec.Code)
			require.Equal(t, ownersapi.OwnerContextDto{
				OwnerId:               q.owner.ID.String(),
				CanSeeAllOwners:       tt.all,
				CanSeeAllServices:     tt.all,
				CanUseAdminOperations: tt.all,
			}, testutil.DecodeJSON[ownersapi.OwnerContextDto](t, rec))
		})
	}
}

func TestGetContextRemovedOwner(t *testing.T) {
	q := &fakeAuth{ownerErr: pgx.ErrNoRows}
	e, tokens := setupAuth(t, q)
	token, err := tokens.Issue(uuid.New(), "admin")
	require.NoError(t, err)

	rec := doWithToken(t, e, contextPath, token)

	require.Equal(t, http.StatusUnauthorized, rec.Code)
}
