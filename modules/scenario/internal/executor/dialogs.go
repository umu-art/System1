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

// До появления serviceId во входящем сообщении используем сервис из seed.sql.
const temporaryDialogServiceID = "00000000-0000-0000-0000-000000000101"

func (c dialogsClient) hasParticipant(ctx context.Context, recipient participant) (bool, error) {
	// POST /dialog может создать связь. Сначала проверяем, что клиент уже состоит в сервисе.
	query := url.Values{"id": {recipient.ClientID}, "serviceId": {temporaryDialogServiceID}}
	status, err := c.request(ctx, http.MethodGet, "/api/dialogs/client?"+query.Encode(), nil, http.StatusOK, nil)
	if err != nil || status == http.StatusNotFound {
		return false, err
	}
	if status != http.StatusOK {
		return false, fmt.Errorf("get service client: HTTP %d", status)
	}

	request := dialogsapi.CreateDialogRequest{
		ClientId: recipient.ClientID, ServiceId: temporaryDialogServiceID, Type: dialogsapi.DIALOGTYPE_PRIVATE,
	}
	var dialog dialogsapi.DialogDto
	status, err = c.request(ctx, http.MethodPost, "/api/dialogs/dialog", request, http.StatusCreated, &dialog)
	if err != nil || status == http.StatusNotFound {
		return false, err
	}
	if status != http.StatusCreated {
		return false, fmt.Errorf("resolve private dialog: HTTP %d", status)
	}
	return dialog.Id == recipient.DialogID && dialog.ServiceId == temporaryDialogServiceID &&
		dialog.Type == dialogsapi.DIALOGTYPE_PRIVATE && dialog.Status == dialogsapi.DIALOGSTATUS_ACTIVE &&
		slices.Contains(dialog.ClientIds, recipient.ClientID), nil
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
