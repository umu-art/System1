package access_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	sharedaccess "system1/platform/internal/access"
	"system1/platform/s1-owners/access"
)

func TestUserPermissions(t *testing.T) {
	for role, allowed := range map[string]bool{"admin": true, "classic": false} {
		t.Run(role, func(t *testing.T) {
			user := access.User{User: sharedaccess.NewUser(uuid.New(), role)}

			require.Equal(t, allowed, user.CanSeeAllOwners())
			require.Equal(t, allowed, user.CanSeeAllServices())
			require.Equal(t, allowed, user.CanCreateOwner())
		})
	}
}
