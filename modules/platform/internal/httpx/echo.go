package httpx

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"

	"system1/platform/internal/logx"
)

const (
	bodyLimit      = "1M"
	requestTimeout = 10 * time.Second

	// requestIDAttr — поле лога с X-Request-ID.
	requestIDAttr = "http.request.header.x-request-id"
)

type requestIDKey struct{}

// Option снимает общее ограничение с отдельных маршрутов.
type Option func(*options)

type options struct {
	noTimeout   map[string]bool
	noBodyLimit map[string]bool
}

// WithoutTimeout снимает общий таймаут запроса с маршрутов routes, они сами ограничивают своё время.
func WithoutTimeout(routes ...string) Option {
	return func(o *options) {
		for _, r := range routes {
			o.noTimeout[r] = true
		}
	}
}

// WithoutBodyLimit снимает общий лимит тела запроса с маршрутов routes.
func WithoutBodyLimit(routes ...string) Option {
	return func(o *options) {
		for _, r := range routes {
			o.noBodyLimit[r] = true
		}
	}
}

// New создаёт Echo с общими middleware и обработчиком ошибок.
func New(log *slog.Logger, opts ...Option) *echo.Echo {
	o := options{noTimeout: map[string]bool{}, noBodyLimit: map[string]bool{}}
	for _, opt := range opts {
		opt(&o)
	}
	e := echo.New()
	e.HideBanner = true
	e.HidePort = true
	e.HTTPErrorHandler = handleError
	e.Use(
		middleware.RequestIDWithConfig(middleware.RequestIDConfig{
			RequestIDHandler: func(c echo.Context, id string) {
				c.SetRequest(c.Request().WithContext(WithRequestID(c.Request().Context(), id)))
			},
		}),
		requestLogger(log),
		middleware.RecoverWithConfig(middleware.RecoverConfig{
			DisableErrorHandler: true,
			LogErrorFunc: func(_ echo.Context, err error, stack []byte) error {
				return fmt.Errorf("panic: %w\n%s", err, stack)
			},
		}),
		middleware.BodyLimitWithConfig(middleware.BodyLimitConfig{
			Skipper: func(c echo.Context) bool { return o.noBodyLimit[c.Path()] },
			Limit:   bodyLimit,
		}),
		middleware.ContextTimeoutWithConfig(middleware.ContextTimeoutConfig{
			Skipper: func(c echo.Context) bool { return o.noTimeout[c.Path()] },
			Timeout: requestTimeout,
			// Echo по умолчанию отвечает на таймаут 503, а мы отдаём ошибку общему обработчику.
			ErrorHandler: func(err error, _ echo.Context) error { return err },
		}),
	)
	return e
}

// WithRequestID кладёт в контекст X-Request-ID, который HTTP-клиент передаст в вызовы других сервисов, а логгер допишет в записи.
func WithRequestID(ctx context.Context, id string) context.Context {
	ctx = context.WithValue(ctx, requestIDKey{}, id)
	return logx.With(ctx, slog.String(requestIDAttr, id))
}

// RequestID возвращает X-Request-ID текущего запроса.
func RequestID(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}

func requestLogger(log *slog.Logger) echo.MiddlewareFunc {
	return middleware.RequestLoggerWithConfig(middleware.RequestLoggerConfig{
		Skipper:      skipHealth,
		HandleError:  true,
		LogLatency:   true,
		LogMethod:    true,
		LogURIPath:   true,
		LogRoutePath: true,
		LogRequestID: true,
		LogStatus:    true,
		LogError:     true,
		LogValuesFunc: func(c echo.Context, v middleware.RequestLoggerValues) error {
			attrs := []slog.Attr{
				slog.String("http.request.method", v.Method),
				slog.String("http.route", v.RoutePath),
				slog.String("url.path", v.URIPath),
				slog.Int("http.response.status_code", v.Status),
				slog.Float64("http.server.request.duration", v.Latency.Seconds()),
				slog.String(requestIDAttr, v.RequestID),
			}
			level := slog.LevelInfo
			if v.Error != nil {
				attrs = append(attrs, slog.String("exception.message", v.Error.Error()))
			}
			if v.Status >= 500 {
				level = slog.LevelError
			}
			log.LogAttrs(c.Request().Context(), level, "request", attrs...)
			return nil
		},
	})
}

func skipHealth(c echo.Context) bool {
	p := c.Request().URL.Path
	return p == healthzPath || p == readyzPath
}
