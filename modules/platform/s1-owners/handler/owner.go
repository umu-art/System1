package handler

import (
	"github.com/labstack/echo/v4"

	"system1/platform/internal/apperr"
)

type Owner struct{}

func NewOwner() *Owner {
	return &Owner{}
}

func (h *Owner) CreateOwner(_ echo.Context) error {
	return apperr.NotImplemented()
}

func (h *Owner) GetOwner(_ echo.Context) error {
	return apperr.NotImplemented()
}

func (h *Owner) UpdateOwner(_ echo.Context) error {
	return apperr.NotImplemented()
}

func (h *Owner) DeleteOwner(_ echo.Context) error {
	return apperr.NotImplemented()
}

func (h *Owner) ListOwners(_ echo.Context) error {
	return apperr.NotImplemented()
}
