package access_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"system1/platform/internal/access"
	"system1/platform/internal/access/sqlc"
	"system1/platform/internal/apperr"
)

type fakeServices struct {
	sqlc.Querier
	serviceID, ownerID uuid.UUID
}

func (f fakeServices) CanUserSeeService(_ context.Context, arg sqlc.CanUserSeeServiceParams) (bool, error) {
	return arg.ServiceID == f.serviceID && (arg.CanSeeAllServices || arg.UserID == f.ownerID), nil
}

func TestCheckService(t *testing.T) {
	services := fakeServices{serviceID: uuid.New(), ownerID: uuid.New()}
	checker := access.NewChecker(services)

	for _, tt := range []struct {
		name    string
		user    access.User
		allowed bool
	}{
		{"admin", access.NewUser(uuid.New(), "admin"), true},
		{"owner", access.NewUser(services.ownerID, "classic"), true},
		{"another user", access.NewUser(uuid.New(), "classic"), false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			inPath := checker.CheckService(t.Context(), tt.user, services.serviceID)
			inBody := checker.CheckServiceInBody(t.Context(), tt.user, services.serviceID)

			if tt.allowed {
				require.NoError(t, inPath)
				require.NoError(t, inBody)
				return
			}
			err, ok := apperr.As(inPath)
			require.True(t, ok)
			require.Equal(t, apperr.KindNotFound, err.Kind)
			err, ok = apperr.As(inBody)
			require.True(t, ok)
			require.Equal(t, apperr.KindUnprocessable, err.Kind)
		})
	}
}
