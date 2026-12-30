package sales

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/labstack/echo/v4"

	"system1/scenario/internal/workflowhttp"
)

func (s *Server) owner(c echo.Context) (string, error) {
	return workflowhttp.AuthenticatedOwner(c.Request(), s.db)
}

type ownerReader interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func serviceOwner(ctx context.Context, db ownerReader, id string) (string, error) {
	var owner string
	if err := db.QueryRow(ctx, "SELECT owner_id FROM owners.services WHERE id=$1 AND NOT removed", id).Scan(&owner); err != nil {
		return "", storeError(err)
	}
	return owner, nil
}

func (s *Server) checkServiceOwner(c echo.Context, id, owner string) error {
	return checkOwner(c.Request().Context(), s.db, id, owner)
}

func checkOwner(ctx context.Context, db ownerReader, id, owner string) error {
	current, err := serviceOwner(ctx, db, id)
	if err != nil {
		return err
	}
	if current != owner {
		return echo.NewHTTPError(404, "Сервис не найден")
	}
	return nil
}
