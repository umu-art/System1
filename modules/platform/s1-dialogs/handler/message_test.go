package handler_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	dialogsapi "s1_dialogs_api/models"
	"system1/platform/internal/testutil"
	"system1/platform/s1-dialogs/store/sqlc"
)

// withDialog задаёт активный диалог, где клиент — участник, возвращает id клиента и диалога.
func withDialog(d *deps) (clientID, dialogID uuid.UUID) {
	clientID, dialogID = uuid.New(), uuid.New()
	d.q.dialog = &sqlc.DialogsDialog{ID: dialogID, ServiceID: uuid.New(), Type: "private", Status: "active", Created: created}
	d.q.participant = &sqlc.GetParticipantStatusRow{}
	return clientID, dialogID
}

var dialogStatesWithoutReply = map[dialogsapi.SendRestriction]func(d *deps){
	dialogsapi.SENDRESTRICTION_CLIENT_BLOCKED_BOT: func(d *deps) { d.q.dialog.Status = "client_blocked_bot" },
	dialogsapi.SENDRESTRICTION_CLIENT_BLOCKED:     func(d *deps) { d.q.blocked, d.q.participant.Blocked = true, true },
	dialogsapi.SENDRESTRICTION_CLIENT_RESTRICTED:  func(d *deps) { d.q.restricted, d.q.participant.Restricted = true, true },
}

func postMessage(t *testing.T, d *deps, body map[string]any) (int, dialogsapi.MessageDto) {
	t.Helper()
	return postMessageTo(t, d, "/api/dialogs/message", body)
}

func postMessageTo(t *testing.T, d *deps, path string, body map[string]any) (int, dialogsapi.MessageDto) {
	t.Helper()
	rec := testutil.Do(t, d.server(t), http.MethodPost, path, body)
	if rec.Code != http.StatusCreated {
		return rec.Code, dialogsapi.MessageDto{}
	}
	return rec.Code, testutil.DecodeJSON[dialogsapi.MessageDto](t, rec)
}

func inbound(clientID, dialogID uuid.UUID) map[string]any {
	return map[string]any{"dialogId": dialogID, "clientId": clientID, "direction": "inbound", "text": "Здравствуйте!"}
}

func TestCreateMessageInbound(t *testing.T) {
	d := newDeps()
	clientID, dialogID := withDialog(d)
	sentAt := time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC)
	body := inbound(clientID, dialogID)
	body["externalId"] = "4521"
	body["sentAt"] = sentAt

	code, got := postMessage(t, d, body)

	require.Equal(t, http.StatusCreated, code)
	require.Equal(t, dialogID.String(), got.DialogId)
	require.Equal(t, clientID.String(), got.ClientId)
	require.Equal(t, dialogsapi.MESSAGEDIRECTION_INBOUND, got.Direction)
	require.Equal(t, "Здравствуйте!", got.Text)
	require.Equal(t, "4521", got.ExternalId)
	require.True(t, sentAt.Equal(got.SentAt))
	require.Equal(t, dialogsapi.MESSAGEPROCESSINGSTATUS_PENDING, got.ProcessingStatus)
	require.Empty(t, got.DeliveryStatus)
	require.True(t, d.q.touched)
	require.Equal(t, []published{{queue: "s1.dialogs.inbound", body: `{"messageId":"` + got.Id + `"}`}}, d.publisher.msgs)
}

func TestCreateMessageInboundByOwner(t *testing.T) {
	d := newDeps()
	d.q.role = "classic"
	clientID, dialogID := withDialog(d)

	code, got := postMessage(t, d, inbound(clientID, dialogID))

	require.Equal(t, http.StatusCreated, code)
	require.Equal(t, clientID.String(), got.ClientId)
}

func TestCreateMessageOnlyFiles(t *testing.T) {
	d := newDeps()
	clientID, dialogID := withDialog(d)
	fileIDs := []uuid.UUID{uuid.New(), uuid.New()}
	body := inbound(clientID, dialogID)
	body["text"] = " "
	body["fileIds"] = fileIDs

	code, got := postMessage(t, d, body)

	require.Equal(t, http.StatusCreated, code)
	require.Nil(t, d.q.newMessage.Text)
	require.Equal(t, fileIDs, d.q.newMessage.FileIds)
	require.Empty(t, got.Text)
	require.Equal(t, []string{fileIDs[0].String(), fileIDs[1].String()}, got.FileIds)
}

func TestCreateMessageOutbound(t *testing.T) {
	d := newDeps()
	_, dialogID := withDialog(d)

	code, got := postMessage(t, d, map[string]any{"dialogId": dialogID, "direction": "outbound", "text": "Доставка бесплатная"})

	require.Equal(t, http.StatusCreated, code)
	require.Empty(t, got.ClientId)
	require.Equal(t, dialogsapi.MESSAGEDIRECTION_OUTBOUND, got.Direction)
	require.Equal(t, dialogsapi.MESSAGEDELIVERYSTATUS_PENDING, got.DeliveryStatus)
	require.Empty(t, got.ProcessingStatus)
	require.True(t, d.q.touched)
	require.Equal(t, []published{{
		queue: "s1.dialogs.outbound",
		body:  `{"messageId":"` + got.Id + `","dialogId":"` + dialogID.String() + `","text":"Доставка бесплатная"}`,
	}}, d.publisher.msgs)
}

func TestCreateMessageOutboundFiles(t *testing.T) {
	d := newDeps()
	_, dialogID := withDialog(d)
	fileID := uuid.New()

	code, got := postMessage(t, d, map[string]any{"dialogId": dialogID, "direction": "outbound", "fileIds": []uuid.UUID{fileID}})

	require.Equal(t, http.StatusCreated, code)
	require.Equal(t, []published{{
		queue: "s1.dialogs.outbound",
		body:  `{"messageId":"` + got.Id + `","dialogId":"` + dialogID.String() + `","fileIds":["` + fileID.String() + `"]}`,
	}}, d.publisher.msgs)
}

func TestCreateMessageOutboundButtons(t *testing.T) {
	d := newDeps()
	_, dialogID := withDialog(d)
	buttons := []dialogsapi.MessageButton{
		{Text: "Вариант A", Command: "/opt_a"},
		{Text: "Оплатить", Url: "https://pay.example/123"},
	}

	code, got := postMessage(t, d, map[string]any{"dialogId": dialogID, "direction": "outbound", "text": "Выберите", "buttons": buttons})

	require.Equal(t, http.StatusCreated, code)
	require.Equal(t, buttons, got.Buttons)
	require.Equal(t, []published{{
		queue: "s1.dialogs.outbound",
		body: `{"messageId":"` + got.Id + `","dialogId":"` + dialogID.String() + `","text":"Выберите",` +
			`"buttons":[{"text":"Вариант A","command":"/opt_a"},{"text":"Оплатить","url":"https://pay.example/123"}]}`,
	}}, d.publisher.msgs)
}

func TestInternalCreateMessageOutboundNotServed(t *testing.T) {
	for restriction, set := range dialogStatesWithoutReply {
		t.Run(string(restriction), func(t *testing.T) {
			d := newDeps()
			_, dialogID := withDialog(d)
			set(d)

			code, got := postMessageTo(t, d, "/internal/dialogs/message", map[string]any{"dialogId": dialogID, "direction": "outbound", "text": "Ответ"})

			require.Equal(t, http.StatusCreated, code)
			require.Equal(t, dialogsapi.MESSAGEDELIVERYSTATUS_FAILED, got.DeliveryStatus)
			require.Empty(t, d.publisher.msgs)
		})
	}
}

func TestCreateMessageOutboundNotServed(t *testing.T) {
	for restriction, set := range dialogStatesWithoutReply {
		t.Run(string(restriction), func(t *testing.T) {
			d := newDeps()
			_, dialogID := withDialog(d)
			set(d)

			code, _ := postMessage(t, d, map[string]any{"dialogId": dialogID, "direction": "outbound", "text": "Ответ"})

			require.Equal(t, http.StatusConflict, code)
			require.Nil(t, d.q.newMessage)
			require.Empty(t, d.publisher.msgs)
		})
	}
}

func TestCreateMessageDuplicateExternalID(t *testing.T) {
	d := newDeps()
	clientID, dialogID := withDialog(d)
	d.q.existing = &sqlc.DialogsMessage{
		ID: uuid.New(), DialogID: dialogID, ClientID: &clientID, Direction: "inbound", Text: ptr("Здравствуйте!"),
		ExternalID: ptr("4521"), ProcessingStatus: ptr("processed"), Created: created,
	}
	body := inbound(clientID, dialogID)
	body["externalId"] = "4521"

	code, got := postMessage(t, d, body)

	require.Equal(t, http.StatusCreated, code)
	require.Equal(t, d.q.existing.ID.String(), got.Id)
	require.Nil(t, d.q.newMessage)
	require.Empty(t, d.publisher.msgs)
}

func TestCreateMessageNotForEngine(t *testing.T) {
	for restriction, set := range dialogStatesWithoutReply {
		t.Run(string(restriction), func(t *testing.T) {
			d := newDeps()
			clientID, dialogID := withDialog(d)
			set(d)

			code, got := postMessage(t, d, inbound(clientID, dialogID))

			require.Equal(t, http.StatusCreated, code)
			require.Equal(t, dialogsapi.MESSAGEPROCESSINGSTATUS_PROCESSED, got.ProcessingStatus)
			require.Empty(t, d.publisher.msgs)
		})
	}
}

func TestCreateMessagePublishFailed(t *testing.T) {
	d := newDeps()
	clientID, dialogID := withDialog(d)
	d.publisher.err = errors.New("rabbitmq unavailable")

	code, got := postMessage(t, d, inbound(clientID, dialogID))

	require.Equal(t, http.StatusCreated, code)
	require.Equal(t, dialogsapi.MESSAGEPROCESSINGSTATUS_PENDING, got.ProcessingStatus)
}

func TestCreateMessageNotFound(t *testing.T) {
	t.Run("нет диалога", func(t *testing.T) {
		d := newDeps()

		code, _ := postMessage(t, d, map[string]any{"dialogId": uuid.New(), "direction": "outbound", "text": "Ответ"})

		require.Equal(t, http.StatusNotFound, code)
		require.Nil(t, d.q.newMessage)
	})
	t.Run("клиент не участник", func(t *testing.T) {
		d := newDeps()
		_, dialogID := withDialog(d)
		d.q.participant = nil

		code, _ := postMessage(t, d, inbound(uuid.New(), dialogID))

		require.Equal(t, http.StatusNotFound, code)
		require.Nil(t, d.q.newMessage)
		require.Empty(t, d.publisher.msgs)
	})
}

func TestCreateMessageForeignDialogLooksMissing(t *testing.T) {
	d := newDeps()
	d.q.role = "classic"
	d.q.serviceVisible = false
	_, foreignDialogID := withDialog(d)
	server := d.server(t)

	foreign := testutil.Do(t, server, http.MethodPost, "/api/dialogs/message",
		map[string]any{"dialogId": foreignDialogID, "direction": "outbound", "text": "Ответ"})
	missing := testutil.Do(t, server, http.MethodPost, "/api/dialogs/message",
		map[string]any{"dialogId": uuid.New(), "direction": "outbound", "text": "Ответ"})

	require.Equal(t, http.StatusNotFound, foreign.Code, foreign.Body.String())
	require.Equal(t, http.StatusNotFound, missing.Code, missing.Body.String())
	require.Equal(t, missing.Body.String(), foreign.Body.String())
	require.Nil(t, d.q.newMessage)
	require.Empty(t, d.publisher.msgs)
}

func TestCreateMessageInvalid(t *testing.T) {
	clientID, dialogID := uuid.New(), uuid.New()
	for name, body := range map[string]map[string]any{
		"inbound без clientId":  {"dialogId": dialogID, "direction": "inbound", "text": "Привет"},
		"outbound с clientId":   {"dialogId": dialogID, "clientId": clientID, "direction": "outbound", "text": "Ответ"},
		"outbound с externalId": {"dialogId": dialogID, "direction": "outbound", "text": "Ответ", "externalId": "1"},
		"нет text и fileIds":    {"dialogId": dialogID, "clientId": clientID, "direction": "inbound", "text": " "},
		"fileIds не uuid":       {"dialogId": dialogID, "direction": "outbound", "fileIds": []string{"abc"}},
		"неизвестный direction": {"dialogId": dialogID, "direction": "sideways", "text": "Привет"},
		"dialogId не uuid":      {"dialogId": "abc", "direction": "outbound", "text": "Ответ"},
		"inbound с buttons":     {"dialogId": dialogID, "clientId": clientID, "direction": "inbound", "text": "Привет", "buttons": []map[string]any{{"text": "A", "command": "/a"}}},
		"кнопка без text":       {"dialogId": dialogID, "direction": "outbound", "text": "Ответ", "buttons": []map[string]any{{"text": " ", "command": "/a"}}},
		"кнопка без действия":   {"dialogId": dialogID, "direction": "outbound", "text": "Ответ", "buttons": []map[string]any{{"text": "A"}}},
		"кнопка с двумя":        {"dialogId": dialogID, "direction": "outbound", "text": "Ответ", "buttons": []map[string]any{{"text": "A", "command": "/a", "url": "https://a.ru"}}},
		"кривая command":        {"dialogId": dialogID, "direction": "outbound", "text": "Ответ", "buttons": []map[string]any{{"text": "A", "command": "opt"}}},
		"кривой url":            {"dialogId": dialogID, "direction": "outbound", "text": "Ответ", "buttons": []map[string]any{{"text": "A", "url": "ftp://a.ru"}}},
		"длинный externalId":    {"dialogId": dialogID, "clientId": clientID, "direction": "inbound", "text": "Привет", "externalId": strings.Repeat("1", 256)},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDeps()

			code, _ := postMessage(t, d, body)

			require.Equal(t, http.StatusBadRequest, code)
			require.Zero(t, d.q.calls)
		})
	}
}

func TestCreateMessageDBError(t *testing.T) {
	d := newDeps()
	clientID, dialogID := withDialog(d)
	d.q.err = errors.New("connection refused")

	code, _ := postMessage(t, d, inbound(clientID, dialogID))

	require.Equal(t, http.StatusInternalServerError, code)
	require.Empty(t, d.publisher.msgs)
}

// withInbound задаёт входящее сообщение клиента в статусе status.
func withInbound(d *deps, status string) *sqlc.DialogsMessage {
	clientID := uuid.New()
	d.q.message = &sqlc.DialogsMessage{
		ID: uuid.New(), DialogID: uuid.New(), ClientID: &clientID, Direction: "inbound", Text: ptr("Здравствуйте!"),
		ProcessingStatus: ptr(status), Created: created,
	}
	d.q.sender = sqlc.GetSenderStatusRow{DialogStatus: "active", ServiceID: uuid.New()}
	return d.q.message
}

func takeMessage(t *testing.T, d *deps, body map[string]any) int {
	t.Helper()
	return testutil.Do(t, d.server(t), http.MethodPost, "/internal/dialogs/message/take", body).Code
}

func TestTakeMessage(t *testing.T) {
	d := newDeps()
	msg := withInbound(d, "pending")

	rec := testutil.Do(t, d.server(t), http.MethodPost, "/internal/dialogs/message/take", map[string]any{"messageId": msg.ID})

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := testutil.DecodeJSON[dialogsapi.MessageDto](t, rec)
	require.Equal(t, msg.ID.String(), got.Id)
	require.Equal(t, msg.DialogID.String(), got.DialogId)
	require.Equal(t, msg.ClientID.String(), got.ClientId)
	require.Equal(t, d.q.sender.ServiceID.String(), got.ServiceId)
	require.Equal(t, "Здравствуйте!", got.Text)
	require.Equal(t, dialogsapi.MESSAGEPROCESSINGSTATUS_PROCESSING, got.ProcessingStatus)
}

func TestTakeMessageAlreadyTaken(t *testing.T) {
	for _, status := range []string{"processing", "processed"} {
		t.Run(status, func(t *testing.T) {
			d := newDeps()
			msg := withInbound(d, status)

			require.Equal(t, http.StatusConflict, takeMessage(t, d, map[string]any{"messageId": msg.ID}))
		})
	}
}

func TestTakeMessageNotFound(t *testing.T) {
	require.Equal(t, http.StatusNotFound, takeMessage(t, newDeps(), map[string]any{"messageId": uuid.New()}))
}

func TestTakeMessageClientNotServed(t *testing.T) {
	for name, sender := range map[string]sqlc.GetSenderStatusRow{
		"клиент заблокирован владельцем": {Blocked: true, DialogStatus: "active"},
		"тариф не позволяет":             {Restricted: true, DialogStatus: "active"},
		"клиент заблокировал бота":       {DialogStatus: "client_blocked_bot"},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDeps()
			msg := withInbound(d, "pending")
			d.q.sender = sender

			require.Equal(t, http.StatusConflict, takeMessage(t, d, map[string]any{"messageId": msg.ID}))
			require.True(t, d.q.skipped)
		})
	}
}

func TestTakeMessageEarlierUnprocessed(t *testing.T) {
	d := newDeps()
	msg := withInbound(d, "pending")
	d.q.earlier = true

	require.Equal(t, http.StatusLocked, takeMessage(t, d, map[string]any{"messageId": msg.ID}))
}

func TestTakeMessageInvalid(t *testing.T) {
	for name, body := range map[string]map[string]any{
		"нет messageId":     {},
		"messageId не uuid": {"messageId": "abc"},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDeps()

			require.Equal(t, http.StatusBadRequest, takeMessage(t, d, body))
			require.Zero(t, d.q.calls)
		})
	}
}

func TestTakeMessageDBError(t *testing.T) {
	d := newDeps()
	msg := withInbound(d, "pending")
	d.q.err = errors.New("connection refused")

	require.Equal(t, http.StatusInternalServerError, takeMessage(t, d, map[string]any{"messageId": msg.ID}))
}

func markProcessed(t *testing.T, d *deps, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	return testutil.Do(t, d.server(t), http.MethodPost, "/api/dialogs/message/processed", body)
}

func TestMarkMessageProcessed(t *testing.T) {
	for _, path := range []string{"/api/dialogs/message/processed", "/internal/dialogs/message/processed"} {
		t.Run(path, func(t *testing.T) {
			d := newDeps()
			d.q.markRows = 1

			rec := testutil.Do(t, d.server(t), http.MethodPost, path, map[string]any{"messageId": uuid.New()})

			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			require.Empty(t, rec.Body.String())
		})
	}
}

func TestMarkMessageProcessedNotFound(t *testing.T) {
	require.Equal(t, http.StatusNotFound, markProcessed(t, newDeps(), map[string]any{"messageId": uuid.New()}).Code)
}

func TestMarkMessageProcessedInvalid(t *testing.T) {
	for name, body := range map[string]map[string]any{
		"нет messageId":     {},
		"messageId не uuid": {"messageId": "abc"},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDeps()

			require.Equal(t, http.StatusBadRequest, markProcessed(t, d, body).Code)
			require.Zero(t, d.q.calls)
		})
	}
}

func TestMarkMessageProcessedDBError(t *testing.T) {
	d := newDeps()
	d.q.err = errors.New("connection refused")

	require.Equal(t, http.StatusInternalServerError, markProcessed(t, d, map[string]any{"messageId": uuid.New()}).Code)
}

func reportDelivery(t *testing.T, d *deps, body map[string]any) int {
	t.Helper()
	return testutil.Do(t, d.server(t), http.MethodPost, "/internal/dialogs/message/delivery", body).Code
}

func TestReportMessageDeliverySent(t *testing.T) {
	id := uuid.New()
	d := newDeps()
	d.q.deliveryRows = 1

	rec := testutil.Do(t, d.server(t), http.MethodPost, "/internal/dialogs/message/delivery",
		map[string]any{"messageId": id.String(), "result": "sent", "externalId": "4522"})

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Empty(t, rec.Body.String())
	require.Equal(t, id, d.q.delivery.ID)
	require.Equal(t, "sent", *d.q.delivery.DeliveryStatus)
	require.Equal(t, "4522", *d.q.delivery.ExternalID)
}

func TestReportMessageDeliveryFailed(t *testing.T) {
	d := newDeps()
	d.q.deliveryRows = 1

	code := reportDelivery(t, d, map[string]any{"messageId": uuid.NewString(), "result": "failed", "externalId": "4522"})

	require.Equal(t, http.StatusOK, code)
	require.Equal(t, "failed", *d.q.delivery.DeliveryStatus)
	require.Nil(t, d.q.delivery.ExternalID)
}

func TestReportMessageDeliveryNotFound(t *testing.T) {
	require.Equal(t, http.StatusNotFound, reportDelivery(t, newDeps(),
		map[string]any{"messageId": uuid.NewString(), "result": "sent"}))
}

func TestReportMessageDeliveryDBError(t *testing.T) {
	d := newDeps()
	d.q.err = errors.New("connection refused")

	require.Equal(t, http.StatusInternalServerError, reportDelivery(t, d,
		map[string]any{"messageId": uuid.NewString(), "result": "sent"}))
}

func TestReportMessageDeliveryInvalid(t *testing.T) {
	for name, body := range map[string]map[string]any{
		"нет messageId":      {"result": "sent"},
		"messageId не uuid":  {"messageId": "abc", "result": "sent"},
		"нет result":         {"messageId": uuid.NewString()},
		"неизвестный result": {"messageId": uuid.NewString(), "result": "pending"},
		"externalId длиннее": {"messageId": uuid.NewString(), "result": "sent", "externalId": strings.Repeat("1", 256)},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDeps()
			d.q.deliveryRows = 1

			require.Equal(t, http.StatusBadRequest, reportDelivery(t, d, body))
			require.Zero(t, d.q.calls)
		})
	}
}

func getMessage(t *testing.T, d *deps, id, serviceID string) (int, string) {
	t.Helper()
	rec := testutil.Do(t, d.server(t), http.MethodGet, "/api/dialogs/message?id="+id+"&serviceId="+serviceID, nil)
	return rec.Code, rec.Body.String()
}

func TestGetMessage(t *testing.T) {
	d := newDeps()
	clientID := uuid.New()
	d.q.messageService = uuid.New()
	d.q.message = &sqlc.DialogsMessage{
		ID:               uuid.New(),
		DialogID:         uuid.New(),
		ClientID:         &clientID,
		Direction:        "inbound",
		Text:             ptr("Здравствуйте"),
		ExternalID:       ptr("4521"),
		ProcessingStatus: ptr("pending"),
		Created:          created,
	}
	msg := d.q.message

	rec := testutil.Do(t, d.server(t), http.MethodGet,
		"/api/dialogs/message?id="+msg.ID.String()+"&serviceId="+d.q.messageService.String(), nil)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, dialogsapi.MessageDto{
		Id:               msg.ID.String(),
		DialogId:         msg.DialogID.String(),
		ClientId:         clientID.String(),
		Direction:        dialogsapi.MESSAGEDIRECTION_INBOUND,
		Text:             "Здравствуйте",
		ExternalId:       "4521",
		ProcessingStatus: dialogsapi.MESSAGEPROCESSINGSTATUS_PENDING,
		Created:          created,
	}, testutil.DecodeJSON[dialogsapi.MessageDto](t, rec))
}

func TestGetMessageNotFound(t *testing.T) {
	d := newDeps()
	d.q.message = &sqlc.DialogsMessage{ID: uuid.New()}
	d.q.messageService = uuid.New()

	code, body := getMessage(t, d, d.q.message.ID.String(), uuid.NewString())

	require.Equal(t, http.StatusNotFound, code, body)
}

func TestGetMessageInvalidID(t *testing.T) {
	for name, query := range map[string][2]string{
		"нет id":            {"", uuid.NewString()},
		"id не uuid":        {"abc", uuid.NewString()},
		"нет serviceId":     {uuid.NewString(), ""},
		"serviceId не uuid": {uuid.NewString(), "abc"},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDeps()

			code, body := getMessage(t, d, query[0], query[1])

			require.Equal(t, http.StatusBadRequest, code, body)
			require.Zero(t, d.q.calls)
		})
	}
}

func TestGetMessageDBError(t *testing.T) {
	d := newDeps()
	d.q.err = errors.New("connection refused")

	code, _ := getMessage(t, d, uuid.NewString(), uuid.NewString())

	require.Equal(t, http.StatusInternalServerError, code)
}

func TestListMessages(t *testing.T) {
	d := newDeps()
	serviceID, dialogID := uuid.New(), uuid.New()
	d.q.dialog = &sqlc.DialogsDialog{ID: dialogID, ServiceID: serviceID}
	d.q.messages = []sqlc.DialogsMessage{{
		ID:             uuid.New(),
		DialogID:       dialogID,
		Direction:      "outbound",
		Text:           ptr("Доставка бесплатная"),
		DeliveryStatus: ptr("sent"),
		Created:        created,
	}}
	msg := d.q.messages[0]

	rec := testutil.Do(t, d.server(t), http.MethodGet, "/api/dialogs/message/list?serviceId="+serviceID.String()+
		"&dialogId="+dialogID.String()+"&page=3&size=2", nil)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, dialogsapi.MessagePageDto{
		Items: []dialogsapi.MessageDto{{
			Id:             msg.ID.String(),
			DialogId:       dialogID.String(),
			Direction:      dialogsapi.MESSAGEDIRECTION_OUTBOUND,
			Text:           "Доставка бесплатная",
			DeliveryStatus: dialogsapi.MESSAGEDELIVERYSTATUS_SENT,
			Created:        created,
		}},
		Page:  3,
		Size:  2,
		Total: 1,
	}, testutil.DecodeJSON[dialogsapi.MessagePageDto](t, rec))
	require.Equal(t, sqlc.ListMessagesParams{ServiceID: serviceID, DialogID: &dialogID, Skip: 6, Size: 2}, *d.q.listMessages)
	require.Equal(t, sqlc.CountMessagesParams{ServiceID: serviceID, DialogID: &dialogID}, *d.q.countMessages)
}

func TestListMessagesDialogOfAnotherService(t *testing.T) {
	d := newDeps()
	_, dialogID := withDialog(d)

	rec := testutil.Do(t, d.server(t), http.MethodGet,
		"/api/dialogs/message/list?serviceId="+uuid.NewString()+"&dialogId="+dialogID.String(), nil)

	require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
	require.Nil(t, d.q.listMessages)
}

func TestListMessagesDefaults(t *testing.T) {
	d := newDeps()
	serviceID := uuid.New()

	rec := testutil.Do(t, d.server(t), http.MethodGet, "/api/dialogs/message/list?serviceId="+serviceID.String(), nil)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, dialogsapi.MessagePageDto{Items: []dialogsapi.MessageDto{}, Page: 0, Size: 20, Total: 0},
		testutil.DecodeJSON[dialogsapi.MessagePageDto](t, rec))
	require.Equal(t, sqlc.ListMessagesParams{ServiceID: serviceID, Size: 20}, *d.q.listMessages)
}

func TestListMessagesInvalid(t *testing.T) {
	serviceID := uuid.NewString()
	for name, query := range map[string]string{
		"нет serviceId":     "",
		"serviceId не uuid": "serviceId=abc",
		"dialogId не uuid":  "serviceId=" + serviceID + "&dialogId=abc",
		"page не число":     "serviceId=" + serviceID + "&page=x",
		"size 0":            "serviceId=" + serviceID + "&size=0",
	} {
		t.Run(name, func(t *testing.T) {
			d := newDeps()

			rec := testutil.Do(t, d.server(t), http.MethodGet, "/api/dialogs/message/list?"+query, nil)

			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
			require.Zero(t, d.q.calls)
		})
	}
}

func TestListMessagesDBError(t *testing.T) {
	d := newDeps()
	d.q.err = errors.New("connection refused")

	rec := testutil.Do(t, d.server(t), http.MethodGet, "/api/dialogs/message/list?serviceId="+uuid.NewString(), nil)

	require.Equal(t, http.StatusInternalServerError, rec.Code)
}
