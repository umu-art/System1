package sales

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/labstack/echo/v4"

	"s1_sales_api/models"
)

var botName = regexp.MustCompile("^[a-zA-Z0-9_]{5,32}$")

// A run may not have been committed when its first invoice is created.
func (s *Server) returnURL(ctx context.Context, in models.CreateSalesPayment) string {
	if in.DialogId != "" && in.ClientId != "" {
		lookup, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		var name string
		err := s.db.QueryRow(lookup, `SELECT min(c.bot_username)
    FROM channels_gateway.channel_bindings b JOIN channels_gateway.channels c ON b.channel_id=c.id
    WHERE b.dialog_id=$1 AND b.client_id=$2 AND c.service_id=$3
      AND c.platform='telegram' AND c.status='active' AND NOT c.removed
    HAVING count(distinct c.id)=1`, in.DialogId, in.ClientId, in.ServiceId).Scan(&name)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			// A channel lookup error should not prevent checkout.
			slog.WarnContext(ctx, "sales.return.lookup_failed", "service_id", in.ServiceId, "run_id", in.RunId)
		}
		if name = strings.TrimPrefix(name, "@"); err == nil && botName.MatchString(name) {
			return "https://t.me/" + name
		}
	}
	if os.Getenv("S1_ENV") == "prod" {
		return "https://system1.pro/api/sales/return"
	}
	return "https://stage.system1.pro/api/sales/return"
}

func (s *Server) SalesReturn(c echo.Context) error {
	return c.String(http.StatusOK, "Окно можно закрыть")
}
