package handler

import (
	"net/http"

	"github.com/labstack/echo/v4"

	filesapi "s1_files_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/httpx"
	"system1/platform/s1-files/service"
)

type File struct {
	svc *service.File
}

func NewFile(svc *service.File) *File {
	return &File{svc: svc}
}

func (h *File) ImportFile(c echo.Context) error {
	var req filesapi.ImportFileRequest
	if err := httpx.BindJSON(c, &req); err != nil {
		return err
	}
	serviceID, err := parseUUID("serviceId", req.ServiceId)
	if err != nil {
		return err
	}
	dialogID, err := parseUUID("dialogId", req.DialogId)
	if err != nil {
		return err
	}
	if err := checkSource(req.Source); err != nil {
		return err
	}
	if err := checkKind(req.Kind); err != nil {
		return err
	}
	if err := checkMeta(req.MimeType, req.Name); err != nil {
		return err
	}
	dto, err := h.svc.Import(c.Request().Context(), serviceID, dialogID, req)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusCreated, dto)
}

func (h *File) UploadFile(c echo.Context) error {
	serviceID, err := httpx.QueryUUID(c, "serviceId")
	if err != nil {
		return err
	}
	dialogID, err := httpx.QueryUUID(c, "dialogId")
	if err != nil {
		return err
	}
	up, err := uploadParams(c)
	if err != nil {
		return err
	}
	dto, err := h.svc.Upload(c.Request().Context(), serviceID, dialogID, up)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusCreated, dto)
}

func (h *File) GetFile(echo.Context) error {
	return apperr.NotImplemented()
}

func (h *File) GetFileContent(echo.Context) error {
	return apperr.NotImplemented()
}

func (h *File) DeleteFile(echo.Context) error {
	return apperr.NotImplemented()
}

func (h *File) ListFiles(echo.Context) error {
	return apperr.NotImplemented()
}
