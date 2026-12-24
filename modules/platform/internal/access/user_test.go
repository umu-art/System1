package access_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"system1/platform/internal/access"
)

func TestUserPermissions(t *testing.T) {
	for role, allowed := range map[string]bool{"admin": true, "classic": false} {
		t.Run(role, func(t *testing.T) {
			user := access.NewUser(uuid.New(), role)

			require.Equal(t, allowed, user.IsAdmin())
			require.Equal(t, allowed, user.CanSeeAllServices())
			require.Equal(t, allowed, user.CanUseAdminOperations())
		})
	}
}
