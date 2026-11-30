package executor

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/labstack/echo/v4"

	dialogsapi "s1_dialogs_api/models"
)

type dialogsClient struct {
	baseURL string
	http    *http.Client
}

func newDialogsClient(base string) (dialogsClient, error) {
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return dialogsClient{}, fmt.Errorf("DIALOGS_URL must be an HTTP(S) base URL")
	}
	return dialogsClient{
		baseURL: strings.TrimRight(u.String(), "/"),
		http:    &http.Client{Timeout: 5 * time.Second},
	}, nil
}

func (m *Messaging) checkParticipant(ctx context.Context, recipient participant, serviceID string) error {
	query := url.Values{"id": {recipient.DialogID}, "serviceId": {serviceID}}
	var dialog dialogsapi.DialogDto
	status, err := m.dialogs.request(ctx, http.MethodGet, "/api/dialogs/dialog?"+query.Encode(), nil, http.StatusOK, &dialog)
	if err != nil || (status != http.StatusOK && status != http.StatusNotFound) {
		return echo.NewHTTPError(http.StatusServiceUnavailable, "Could not check dialog")
	}
	if status == http.StatusNotFound || dialog.Id != recipient.DialogID || dialog.ServiceId != serviceID ||
		dialog.Type != dialogsapi.DIALOGTYPE_PRIVATE || dialog.Status != dialogsapi.DIALOGSTATUS_ACTIVE || !slices.Contains(dialog.ClientIds, recipient.ClientID) {
		return echo.NewHTTPError(http.StatusNotFound, "Dialog participant not found")
	}
	return nil
}

func (c dialogsClient) request(ctx context.Context, method, path string, data any, want int, result any) (int, error) {
	var body []byte
	if data != nil {
		var err error
		body, err = json.Marshal(data)
		if err != nil {
			return 0, err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	if data != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	response, err := c.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer response.Body.Close()
	if response.StatusCode == want && result != nil {
		if err := json.NewDecoder(response.Body).Decode(result); err != nil {
			return 0, err
		}
	} else {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 16<<10))
	}
	return response.StatusCode, nil
}
