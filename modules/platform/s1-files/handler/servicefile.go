package handler

import (
	"net/http"

	"github.com/labstack/echo/v4"

	filesapi "s1_files_api/models"
	"system1/platform/internal/httpx"
	"system1/platform/s1-files/service"
)

// ServiceFile обрабатывает общие файлы сервиса.
type ServiceFile struct {
	svc *service.File
}

func NewServiceFile(svc *service.File) *ServiceFile {
	return &ServiceFile{svc: svc}
}

func (h *ServiceFile) ImportServiceFile(c echo.Context) error {
	var req filesapi.ImportServiceFileRequest
	if err := httpx.BindJSON(c, &req); err != nil {
		return err
	}
	serviceID, err := parseUUID("serviceId", req.ServiceId)
	if err != nil {
		return err
	}
	if err := checkImport(req.Source, req.Kind, req.MimeType, req.Name); err != nil {
		return err
	}
	dto, err := h.svc.ImportService(c.Request().Context(), serviceID, req)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusCreated, dto)
}

func (h *ServiceFile) UploadServiceFile(c echo.Context) error {
	serviceID, err := httpx.QueryUUID(c, "serviceId")
	if err != nil {
		return err
	}
	up, err := uploadParams(c)
	if err != nil {
		return err
	}
	dto, err := h.svc.UploadService(c.Request().Context(), serviceID, up)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusCreated, dto)
}

func (h *ServiceFile) ListServiceFiles(c echo.Context) error {
	serviceID, err := httpx.QueryUUID(c, "serviceId")
	if err != nil {
		return err
	}
	page, size, err := pageParams(c)
	if err != nil {
		return err
	}
	dto, err := h.svc.ListService(c.Request().Context(), serviceID, page, size)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, dto)
}
