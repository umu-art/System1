package handler

import (
	"net/http"

	"github.com/labstack/echo/v4"

	"system1/platform/internal/access"
	"system1/platform/internal/auth"
	"system1/platform/internal/httpx"
	"system1/platform/s1-files/service"
)

// DialogFile обрабатывает файлы одного диалога.
type DialogFile struct {
	access *access.Checker
	svc    *service.File
}

func NewDialogFile(checker *access.Checker, svc *service.File) *DialogFile {
	return &DialogFile{access: checker, svc: svc}
}

func (h *DialogFile) ListDialogFiles(c echo.Context) error {
	serviceID, err := httpx.QueryUUID(c, "serviceId")
	if err != nil {
		return err
	}
	dialogID, err := httpx.QueryUUID(c, "dialogId")
	if err != nil {
		return err
	}
	page, size, err := pageParams(c)
	if err != nil {
		return err
	}
	if err := h.access.CheckService(c.Request().Context(), auth.CurrentUser(c), serviceID); err != nil {
		return err
	}
	dto, err := h.svc.ListDialog(c.Request().Context(), serviceID, dialogID, page, size)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, dto)
}
