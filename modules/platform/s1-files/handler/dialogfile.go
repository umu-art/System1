package handler

import (
	"net/http"

	"github.com/labstack/echo/v4"

	"system1/platform/internal/httpx"
	"system1/platform/s1-files/service"
)

// DialogFile обрабатывает файлы одного диалога.
type DialogFile struct {
	svc *service.File
}

func NewDialogFile(svc *service.File) *DialogFile {
	return &DialogFile{svc: svc}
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
	dto, err := h.svc.ListDialog(c.Request().Context(), serviceID, dialogID, page, size)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, dto)
}
