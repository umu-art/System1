package access_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"system1/platform/s1-owners/access"
)

func TestZeroOwnerScopeMatchesNoOwner(t *testing.T) {
	var scope access.OwnerScope

	require.False(t, scope.AllOwners())
	require.Equal(t, uuid.Nil, scope.OwnerID())
}
