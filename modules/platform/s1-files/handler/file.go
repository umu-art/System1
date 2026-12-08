package handler

import (
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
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

func (h *File) GetFile(c echo.Context) error {
	id, serviceID, err := fileParams(c)
	if err != nil {
		return err
	}
	dto, err := h.svc.Get(c.Request().Context(), id, serviceID)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, dto)
}

func (h *File) GetFileContent(c echo.Context) error {
	id, serviceID, err := fileParams(c)
	if err != nil {
		return err
	}
	rc := http.NewResponseController(c.Response())
	// Срок ставится на соединение, ошибка бывает только у записи без соединения, как в тестах.
	setWriteDeadline := func(t time.Time) { _ = rc.SetWriteDeadline(t) }
	dto, body, err := h.svc.Content(c.Request().Context(), id, serviceID, setWriteDeadline)
	if err != nil {
		return err
	}
	defer func() { _ = body.Close() }()
	c.Response().Header().Set(echo.HeaderContentLength, strconv.FormatInt(dto.Size, 10))
	return c.Stream(http.StatusOK, dto.MimeType, body)
}

func (h *File) DeleteFile(c echo.Context) error {
	id, serviceID, err := fileParams(c)
	if err != nil {
		return err
	}
	if err := h.svc.Delete(c.Request().Context(), id, serviceID); err != nil {
		return err
	}
	return c.NoContent(http.StatusNoContent)
}

// fileParams читает id файла и serviceId из query.
func fileParams(c echo.Context) (uuid.UUID, uuid.UUID, error) {
	id, err := httpx.QueryUUID(c, "id")
	if err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	serviceID, err := httpx.QueryUUID(c, "serviceId")
	if err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	return id, serviceID, nil
}

func (h *File) ListFiles(echo.Context) error {
	return apperr.NotImplemented()
}
