package sales

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v4"

	"s1_sales_api/handlers"
	"s1_sales_api/models"
	"system1/scenario/internal/workflowhttp"
)

type Server struct {
	db                                            *pgxpool.Pool
	box                                           cipher.AEAD
	provider                                      provider
	http                                          *http.Client
	ownersURL, engineURL, createToken, eventToken string
	test                                          bool
}

func New(db *pgxpool.Pool) (*Server, error) {
	key, err := base64.StdEncoding.DecodeString(os.Getenv("SALES_ENCRYPTION_KEY"))
	if err != nil || len(key) != 32 {
		return nil, errors.New("SALES_ENCRYPTION_KEY must contain a base64 encoded 32-byte key")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	box, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	client := newHTTPClient()
	s := &Server{db: db, box: box, provider: provider{"https://api.yookassa.ru/v3", client}, http: client,
		ownersURL: workflowhttp.Env("OWNERS_URL", "http://s1-owners"), engineURL: workflowhttp.Env("ENGINE_URL", "http://s1-workflow-engine"),
		createToken: os.Getenv("SALES_API_TOKEN"), eventToken: os.Getenv("ENGINE_PAYMENT_EVENT_TOKEN")}
	if len(s.createToken) < 32 || len(s.eventToken) < 32 || s.createToken == s.eventToken {
		return nil, errors.New("two distinct service tokens of at least 32 characters are required")
	}
	switch workflowhttp.Env("SALES_MODE", "test") {
	case "test":
		s.test = true
	case "live":
	default:
		return nil, errors.New("unknown SALES_MODE")
	}
	return s, nil
}
func (s *Server) Routes() *echo.Echo {
	e := workflowhttp.NewServer(s.db, "SELECT id FROM sales.payments LIMIT 0")
	handlers.RouteSalesAPI(e, s)
	return e
}
func storeError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return echo.NewHTTPError(404, "Запись не найдена")
	}
	return err
}
func (s *Server) owner(c echo.Context) (string, error) {
	cookie, err := c.Cookie("s1_token")
	if err != nil {
		return "", echo.NewHTTPError(401)
	}
	req, err := http.NewRequestWithContext(c.Request().Context(), "GET", s.ownersURL+"/api/owners/context", nil)
	if err != nil {
		return "", err
	}
	req.AddCookie(cookie)
	res, err := s.http.Do(req)
	if err != nil {
		return "", echo.NewHTTPError(503, "Сервис владельцев недоступен")
	}
	defer res.Body.Close()
	if res.StatusCode == 401 || res.StatusCode == 403 {
		return "", echo.NewHTTPError(res.StatusCode)
	}
	var data struct {
		OwnerID string `json:"ownerId"`
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 8192)).Decode(&data) != nil || uuid.Validate(data.OwnerID) != nil {
		return "", echo.NewHTTPError(503, "Не удалось подтвердить владельца")
	}
	return data.OwnerID, nil
}
func (s *Server) GetSalesConnection(c echo.Context) error {
	owner, err := s.owner(c)
	if err != nil {
		return err
	}
	id, err := workflowhttp.UUID(c.Param("serviceId"), "serviceId")
	if err != nil {
		return err
	}
	var out models.SalesConnection
	err = s.db.QueryRow(c.Request().Context(), `SELECT c.id,c.shop_id,c.return_url,c.test FROM sales.connections c JOIN owners.services s ON s.id=c.service_id AND s.owner_id=c.owner_id WHERE c.service_id=$1 AND c.owner_id=$2 AND c.test=$3 AND c.active AND NOT s.removed`, id, owner, s.test).Scan(&out.ConnectionId, &out.ShopId, &out.ReturnUrl, &out.Test)
	if err != nil {
		return storeError(err)
	}
	return c.JSON(200, out)
}
func (s *Server) ConnectSalesShop(c echo.Context) error {
	owner, err := s.owner(c)
	if err != nil {
		return err
	}
	ctx := c.Request().Context()
	serviceID, err := workflowhttp.UUID(c.Param("serviceId"), "serviceId")
	if err != nil {
		return err
	}
	var settings models.SalesConnectionSettings
	if err = workflowhttp.ReadJSON(c, &settings); err != nil {
		return err
	}
	u, err := url.Parse(settings.ReturnUrl)
	if err != nil || u.Hostname() == "" || u.Scheme != "https" || u.User != nil || strings.TrimSpace(settings.ShopId) == "" || settings.SecretKey == "" {
		return echo.NewHTTPError(400, "Требуются shopId, секретный ключ и HTTPS-адрес возврата")
	}
	var service string
	if err = s.db.QueryRow(ctx, "SELECT id FROM owners.services WHERE id=$1 AND owner_id=$2 AND NOT removed", serviceID, owner).Scan(&service); err != nil {
		return storeError(err)
	}
	var profile struct {
		Account string `json:"account_id"`
		Test    *bool  `json:"test"`
	}
	if err = s.provider.call(ctx, settings.ShopId, settings.SecretKey, "GET", "/me", "", nil, &profile); err != nil {
		return echo.NewHTTPError(422, "ЮKassa не подтвердила доступ к магазину")
	}
	if profile.Account != settings.ShopId || profile.Test == nil || *profile.Test != s.test {
		return echo.NewHTTPError(422, "Магазин или режим не совпадает")
	}
	cipherKey := s.box.Seal(nil, nil, []byte(settings.SecretKey), []byte(serviceID+"/"+settings.ShopId))
	out := models.SalesConnection{ShopId: settings.ShopId, ReturnUrl: u.String(), Test: s.test}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, "SELECT id FROM owners.services WHERE id=$1 AND owner_id=$2 AND NOT removed FOR UPDATE", serviceID, owner).Scan(&service); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE sales.connections SET active=false WHERE service_id=$1 AND test=$2 AND active", serviceID, s.test); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `INSERT INTO sales.connections(service_id,owner_id,shop_id,secret,return_url,test) VALUES($1,$2,$3,$4,$5,$6)
            ON CONFLICT(service_id,owner_id,test,shop_id) DO UPDATE SET secret=excluded.secret,return_url=excluded.return_url,active=true RETURNING id`, serviceID, owner, settings.ShopId, cipherKey, u.String(), s.test).Scan(&out.ConnectionId)
	})
	if err != nil {
		return storeError(err)
	}
	return c.JSON(200, out)
}
func (s *Server) requireEngine(c echo.Context) error {
	if subtle.ConstantTimeCompare([]byte(c.Request().Header.Get("Authorization")), []byte("Bearer "+s.createToken)) != 1 {
		return echo.NewHTTPError(401)
	}
	return nil
}
