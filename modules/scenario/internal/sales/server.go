package sales

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v4"
	"golang.org/x/sync/singleflight"

	"s1_sales_api/handlers"
	"s1_sales_api/models"
	"system1/scenario/internal/paymentconfig"
	"system1/scenario/internal/workflowhttp"
)

type Server struct {
	notifications                                             *singleflight.Group
	maxWorkerAttempts                                         int
	db                                                        *pgxpool.Pool
	box                                                       cipher.AEAD
	provider                                                  provider
	http                                                      *http.Client
	ownersURL, engineURL, createToken, eventToken, authCookie string
	test                                                      bool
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
	limit, err := paymentconfig.WorkerAttempts()
	if err != nil {
		return nil, err
	}
	invoiceTimeout, err := paymentconfig.InvoiceTimeout()
	if err != nil {
		return nil, err
	}
	client := newHTTPClient(8 * time.Second)
	s := &Server{
		notifications: new(singleflight.Group),
		db:            db, box: box, http: client,
		maxWorkerAttempts: limit,
		provider:          provider{base: workflowhttp.Env("YOOKASSA_API_URL", "https://api.yookassa.ru/v3"), http: client, invoiceHTTP: newHTTPClient(invoiceTimeout)},
		ownersURL:         workflowhttp.Env("OWNERS_URL", "http://s1-owners"),
		engineURL:         workflowhttp.Env("ENGINE_URL", "http://s1-workflow-engine"),
		createToken:       os.Getenv("SALES_API_TOKEN"),
		eventToken:        os.Getenv("ENGINE_PAYMENT_EVENT_TOKEN"),
		authCookie:        workflowhttp.Env("AUTH_COOKIE_NAME", "s1_token"),
	}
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
	e.Use(s.logRequests)
	handlers.RouteSalesAPI(e, s)
	return e
}

func storeError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return echo.NewHTTPError(404, "Запись не найдена")
	}
	return err
}

func (s *Server) readMode(c echo.Context) (bool, error) {
	mode := c.QueryParam("test")
	if mode != "" && mode != "true" && mode != "false" {
		return false, echo.NewHTTPError(400, "Некорректный режим")
	}
	op := requestLog(c, "sales.read")
	op.test, op.outcome = s.test || mode == "true", "read"
	return op.test, nil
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
	if err = s.checkServiceOwner(c, id, owner); err != nil {
		return err
	}
	test, err := s.readMode(c)
	if err != nil {
		return err
	}
	var out models.SalesConnection
	err = s.db.QueryRow(c.Request().Context(), `SELECT c.id,c.shop_id,c.return_url,c.test FROM sales.connections c WHERE c.service_id=$1 AND c.owner_id=$2 AND c.test=$3 AND c.active`, id, owner, test).Scan(&out.Id, &out.ShopId, &out.ReturnUrl, &out.Test)
	if err != nil {
		return storeError(err)
	}
	return c.JSON(200, out)
}

func (s *Server) ConnectSalesShop(c echo.Context) error {
	op := requestLog(c, "shop.connect")
	owner, err := s.owner(c)
	if err != nil {
		return err
	}
	ctx := c.Request().Context()
	op.phase = "validate_request"
	serviceID, err := workflowhttp.UUID(c.Param("serviceId"), "serviceId")
	if err != nil {
		return err
	}
	op.serviceID = serviceID
	var settings models.SalesConnectionSettings
	if err = workflowhttp.ReadJSON(c, &settings); err != nil {
		return err
	}
	test := s.test || settings.Test
	op.test = test
	settings.ReturnUrl = strings.TrimSpace(settings.ReturnUrl)
	if strings.TrimSpace(settings.ShopId) == "" || settings.SecretKey == "" {
		return echo.NewHTTPError(400, "Требуются shopId и секретный ключ")
	}
	if settings.ReturnUrl != "" {
		u, err := url.Parse(settings.ReturnUrl)
		if err != nil || u.Hostname() == "" || u.Scheme != "https" || u.User != nil {
			return echo.NewHTTPError(400, "Укажите HTTPS-адрес возврата или оставьте поле пустым")
		}
	}
	op.phase = "service_owner"
	if err = s.checkServiceOwner(c, serviceID, owner); err != nil {
		return err
	}
	var profile struct {
		Account string `json:"account_id"`
		Test    *bool  `json:"test"`
	}
	op.phase, op.upstreamOperation = "verify_shop", "get_shop"
	if err = s.provider.call(ctx, op, settings.ShopId, settings.SecretKey, "GET", "/me", "", nil, &profile); err != nil {
		return echo.NewHTTPError(422, "ЮKassa не подтвердила доступ к магазину").SetInternal(err)
	}
	if profile.Account != settings.ShopId || profile.Test == nil || *profile.Test != test {
		op.phase = "shop_or_mode_mismatch"
		return echo.NewHTTPError(422, "Магазин или режим не совпадает")
	}
	op.phase = "store_connection"
	cipherKey := s.box.Seal(nil, nil, []byte(settings.SecretKey), []byte(serviceID+"/"+settings.ShopId))
	out := models.SalesConnection{ShopId: settings.ShopId, ReturnUrl: settings.ReturnUrl, Test: test}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		// Serialize shop changes within sales, including the first connection for a service.
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", serviceID); err != nil {
			return err
		}
		if err := checkOwner(ctx, tx, serviceID, owner); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE sales.connections SET active=false WHERE service_id=$1 AND test=$2 AND active", serviceID, test); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `INSERT INTO sales.connections(service_id,owner_id,shop_id,secret,return_url,test) VALUES($1,$2,$3,$4,$5,$6)
            ON CONFLICT(service_id,owner_id,test,shop_id) DO UPDATE SET secret=excluded.secret,return_url=excluded.return_url,active=true RETURNING id`, serviceID, owner, settings.ShopId, cipherKey, settings.ReturnUrl, test).Scan(&out.Id)
	})
	if err != nil {
		return storeError(err)
	}
	op.connectionID, op.outcome = out.Id, "connected"
	return c.JSON(200, out)
}

func (s *Server) requireEngine(c echo.Context) error {
	if len(s.createToken) < 32 || subtle.ConstantTimeCompare([]byte(c.Request().Header.Get("Authorization")), []byte("Bearer "+s.createToken)) != 1 {
		return echo.NewHTTPError(401)
	}
	return nil
}

func (s *Server) Serve(ctx context.Context) error {
	return workflowhttp.ServeContext(ctx, s.Routes(), max(time.Minute, paymentconfig.WriteTimeout(s.provider.invoiceHTTP.Timeout)))
}
