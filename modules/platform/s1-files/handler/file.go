package handler

import (
	"mime"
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

func readImportFileRequest(c echo.Context) (uuid.UUID, uuid.UUID, filesapi.ImportFileRequest, error) {
	var req filesapi.ImportFileRequest
	if err := httpx.BindJSON(c, &req); err != nil {
		return uuid.Nil, uuid.Nil, req, err
	}
	serviceID, err := parseUUID("serviceId", req.ServiceId)
	if err != nil {
		return uuid.Nil, uuid.Nil, req, err
	}
	dialogID, err := parseUUID("dialogId", req.DialogId)
	if err != nil {
		return uuid.Nil, uuid.Nil, req, err
	}
	if err := checkImport(req.Source, req.Kind, req.MimeType, req.Name); err != nil {
		return uuid.Nil, uuid.Nil, req, err
	}
	return serviceID, dialogID, req, nil
}

func (h *File) UploadFile(c echo.Context) error {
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
	return sendFileContent(c, h.svc, id, serviceID)
}

func sendFileContent(c echo.Context, svc *service.File, id, serviceID uuid.UUID) error {
	rc := http.NewResponseController(c.Response())
	// Срок ставится на соединение, ошибка бывает только у записи без соединения, как в тестах.
	setWriteDeadline := func(t time.Time) { _ = rc.SetWriteDeadline(t) }
	dto, body, err := svc.Content(c.Request().Context(), id, serviceID, setWriteDeadline)
	if err != nil {
		return err
	}
	defer func() { _ = body.Close() }()
	headers := c.Response().Header()
	headers.Set(echo.HeaderContentLength, strconv.FormatInt(dto.Size, 10))
	headers.Set(echo.HeaderXContentTypeOptions, "nosniff")
	headers.Set(echo.HeaderContentSecurityPolicy, "sandbox")
	headers.Set(echo.HeaderContentDisposition, contentDisposition(dto.Name))
	return c.Stream(http.StatusOK, dto.MimeType, body)
}

func contentDisposition(name string) string {
	if name != "" {
		if v := mime.FormatMediaType("attachment", map[string]string{"filename": name}); v != "" {
			return v
		}
	}
	return "attachment"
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

func (h *File) ListFiles(c echo.Context) error {
	scope := filesapi.FileScope(c.QueryParam("scope"))
	switch scope {
	case filesapi.FILESCOPE_DIALOG, filesapi.FILESCOPE_SERVICE:
	case "":
		return apperr.Invalid("scope is required")
	default:
		return apperr.Invalid("scope must be dialog or service")
	}
	var serviceID *uuid.UUID
	if c.QueryParam("serviceId") != "" {
		id, err := httpx.QueryUUID(c, "serviceId")
		if err != nil {
			return err
		}
		serviceID = &id
	}
	var kind *filesapi.FileKind
	if v := c.QueryParam("kind"); v != "" {
		k := filesapi.FileKind(v)
		if err := checkKind(k); err != nil {
			return err
		}
		kind = &k
	}
	page, size, err := pageParams(c)
	if err != nil {
		return err
	}
	dto, err := h.svc.List(c.Request().Context(), scope, serviceID, kind, page, size)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, dto)
}
