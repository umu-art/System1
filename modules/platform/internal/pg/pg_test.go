package pg_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"

	"system1/platform/internal/pg"
)

func TestUniqueViolation(t *testing.T) {
	err := fmt.Errorf("create owner: %w", &pgconn.PgError{Code: "23505", ConstraintName: "uk_owners_email"})

	name, ok := pg.UniqueViolation(err)

	require.True(t, ok)
	require.Equal(t, "uk_owners_email", name)
}

func TestUniqueViolationOtherError(t *testing.T) {
	for name, err := range map[string]error{
		"foreign key": &pgconn.PgError{Code: "23503", ConstraintName: "fk_services_on_owner_id"},
		"not pg":      errors.New("connection refused"),
	} {
		t.Run(name, func(t *testing.T) {
			_, ok := pg.UniqueViolation(err)

			require.False(t, ok)
		})
	}
}
