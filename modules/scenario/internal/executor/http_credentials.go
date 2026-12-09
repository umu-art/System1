package executor

import (
	"context"
	"errors"
	"maps"
	"mime"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/labstack/echo/v4"

	"s1_workflow_engine_api/models"
	"system1/scenario/internal/workflowhttp"
)

const httpCredentialEncryptionKey = "WORKFLOW_HTTP_ENCRYPTION_KEY"

var httpCredentialName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)

type credentialDBKey struct{}

func withCredentialDB(ctx context.Context, db rowQuerier) context.Context {
	return context.WithValue(ctx, credentialDBKey{}, db)
}

func credentialOrigin(u *url.URL) string {
	host := strings.ToLower(u.Hostname())
	if port, err := strconv.Atoi(u.Port()); err == nil && port != 443 {
		host = net.JoinHostPort(host, strconv.Itoa(port))
	} else if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return "https://" + host
}

func credentialScope(service, owner, origin, name string) []byte {
	return []byte(strings.Join([]string{service, owner, origin, name}, "\n"))
}

func (h *handler) credentialOwner(c echo.Context) (string, string, error) {
	service, err := workflowhttp.UUID(c.Param("serviceId"), "serviceId")
	if err != nil {
		return "", "", err
	}
	owner, err := workflowhttp.AuthenticatedOwner(c.Request())
	if err != nil {
		return "", "", err
	}
	var authorized bool
	err = h.db.QueryRow(c.Request().Context(), `SELECT EXISTS (
        SELECT 1 FROM owners.services WHERE id=$1 AND owner_id=$2 AND NOT removed)`, service, owner).Scan(&authorized)
	if err != nil {
		return "", "", echo.NewHTTPError(http.StatusServiceUnavailable, "Хранилище ключей недоступно")
	}
	if !authorized {
		return "", "", echo.NewHTTPError(http.StatusNotFound, "Сервис не найден")
	}
	return service, owner, nil
}

func (h *handler) ListHttpCredentials(c echo.Context) error {
	service, owner, err := h.credentialOwner(c)
	if err != nil {
		return err
	}
	if _, err := workflowhttp.CredentialBox(httpCredentialEncryptionKey); err != nil {
		return echo.NewHTTPError(http.StatusServiceUnavailable, "Хранилище ключей недоступно")
	}
	rows, err := h.db.Query(c.Request().Context(), `SELECT origin, name FROM workflow.http_credentials
        WHERE service_id=$1 AND owner_id=$2 ORDER BY origin, name`, service, owner)
	if err != nil {
		return echo.NewHTTPError(http.StatusServiceUnavailable, "Хранилище ключей недоступно")
	}
	refs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (models.HttpCredentialReference, error) {
		var ref models.HttpCredentialReference
		err := row.Scan(&ref.Origin, &ref.Name)
		return ref, err
	})
	if err != nil {
		return echo.NewHTTPError(http.StatusServiceUnavailable, "Хранилище ключей недоступно")
	}
	return c.JSON(http.StatusOK, refs)
}

func (h *handler) SaveHttpCredentials(c echo.Context) error {
	mediaType, _, _ := mime.ParseMediaType(c.Request().Header.Get("Content-Type"))
	if mediaType != "application/json" {
		return echo.NewHTTPError(http.StatusBadRequest, "Требуется JSON")
	}
	service, owner, err := h.credentialOwner(c)
	if err != nil {
		return err
	}
	var settings models.HttpCredentialSettings
	if err := workflowhttp.ReadJSON(c, &settings); err != nil {
		return err
	}
	u, err := url.Parse(settings.Origin)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		u.Path != "" || u.ForceQuery || u.RawQuery != "" || u.Fragment != "" || len(settings.Origin) > 1024 {
		return echo.NewHTTPError(http.StatusBadRequest, "Требуется HTTPS-адрес API без пути или параметров")
	}
	if len(settings.Values) == 0 || len(settings.Values) > 64 {
		return echo.NewHTTPError(http.StatusBadRequest, "Укажите ключи API")
	}
	for name, value := range settings.Values {
		if !httpCredentialName.MatchString(name) || len(value) > 2048 || strings.TrimSpace(value) != value || value == "" ||
			strings.ContainsFunc(value, func(r rune) bool { return r < ' ' || r == 127 }) {
			return echo.NewHTTPError(http.StatusBadRequest, "Некорректное имя или значение ключа API")
		}
	}
	box, err := workflowhttp.CredentialBox(httpCredentialEncryptionKey)
	if err != nil {
		return echo.NewHTTPError(http.StatusServiceUnavailable, "Хранилище ключей недоступно")
	}
	origin := credentialOrigin(u)
	ctx := c.Request().Context()
	err = pgx.BeginFunc(ctx, h.db, func(tx pgx.Tx) error {
		for _, name := range slices.Sorted(maps.Keys(settings.Values)) {
			ciphertext := box.Seal(nil, nil, []byte(settings.Values[name]), credentialScope(service, owner, origin, name))
			if _, err := tx.Exec(ctx, `INSERT INTO workflow.http_credentials (service_id, owner_id, origin, name, secret)
                VALUES ($1,$2,$3,$4,$5) ON CONFLICT (service_id,owner_id,origin,name)
                DO UPDATE SET secret=excluded.secret`, service, owner, origin, name, ciphertext); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return echo.NewHTTPError(http.StatusServiceUnavailable, "Не удалось сохранить ключи API")
	}
	return c.NoContent(http.StatusNoContent)
}

func resolveHTTPCredential(ctx context.Context, service, origin, name string) (string, error) {
	db, ok := ctx.Value(credentialDBKey{}).(rowQuerier)
	if !ok || service == "" {
		return "", errors.New("HTTP credential storage is unavailable")
	}
	box, err := workflowhttp.CredentialBox(httpCredentialEncryptionKey)
	if err != nil {
		return "", errors.New("HTTP credential storage is unavailable")
	}
	var ciphertext []byte
	var owner string
	err = db.QueryRow(ctx, `SELECT c.secret, c.owner_id::text FROM workflow.http_credentials c
        JOIN owners.services s ON s.id=c.service_id AND s.owner_id=c.owner_id AND NOT s.removed
        WHERE c.service_id=$1 AND c.origin=$2 AND c.name=$3`, service, origin, name).Scan(&ciphertext, &owner)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", errors.New("HTTP credential is not configured for this service and origin")
	}
	if err != nil {
		return "", errors.New("HTTP credential storage is unavailable")
	}
	plain, err := box.Open(nil, nil, ciphertext, credentialScope(service, owner, origin, name))
	if err != nil {
		return "", errors.New("HTTP credential cannot be opened")
	}
	return string(plain), nil
}

func graphUsesCredentials(snapshot graph) bool {
	for _, block := range snapshot {
		if workflowhttp.HasHTTPSecret(block.Metadata) {
			return true
		}
	}
	return false
}

func authorizeCredentialGraph(request *http.Request, snapshot graph) error {
	if !graphUsesCredentials(snapshot) {
		return nil
	}
	return workflowhttp.RequireGraphOwner(workflowhttp.WithOwnerRequest(request))
}
