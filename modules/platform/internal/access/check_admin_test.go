package access_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"system1/platform/internal/access"
	"system1/platform/internal/apperr"
)

func TestCheckAdmin(t *testing.T) {
	checker := access.NewChecker(nil)

	require.NoError(t, checker.CheckAdmin(access.NewUser(uuid.New(), "admin")))

	err, ok := apperr.As(checker.CheckAdmin(access.NewUser(uuid.New(), "classic")))
	require.True(t, ok)
	require.Equal(t, apperr.KindForbidden, err.Kind)
}
