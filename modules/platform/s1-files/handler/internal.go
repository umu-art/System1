package handler

import (
	"net/http"

	"github.com/labstack/echo/v4"

	"system1/platform/s1-files/service"
)

type Internal struct {
	svc *service.File
}

func NewInternal(svc *service.File) *Internal {
	return &Internal{svc: svc}
}

func (h *Internal) InternalImportFile(c echo.Context) error {
	serviceID, dialogID, req, err := readImportFileRequest(c)
	if err != nil {
		return err
	}
	dto, err := h.svc.Import(c.Request().Context(), serviceID, dialogID, req)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusCreated, dto)
}

func (h *Internal) InternalUploadFile(c echo.Context) error {
	serviceID, dialogID, up, err := readUploadFileParams(c)
	if err != nil {
		return err
	}
	dto, err := h.svc.Upload(c.Request().Context(), serviceID, dialogID, up)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusCreated, dto)
}

func (h *Internal) InternalGetFileContent(c echo.Context) error {
	id, serviceID, err := fileParams(c)
	if err != nil {
		return err
	}
	return sendFileContent(c, h.svc, id, serviceID)
}
