package main

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v4"

	ownersroutes "s1_owners_api/handlers"
	"system1/platform/s1-owners/handler"
	"system1/platform/s1-owners/service"
	"system1/platform/s1-owners/store/sqlc"
)

func registerRoutes(e *echo.Echo, pool *pgxpool.Pool) {
	q := sqlc.New(pool)
	tx := service.NewTx(pool)
	ownersroutes.RouteOwnerAPI(e, handler.NewOwner(service.NewOwner(tx, q)))
	ownersroutes.RouteServiceAPI(e, handler.NewService(service.NewService(q)))
}
