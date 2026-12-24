package handler_test

import (
	"context"
	"crypto/ed25519"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	dialogsroutes "s1_dialogs_api/handlers"
	sharedaccess "system1/platform/internal/access"
	accesssqlc "system1/platform/internal/access/sqlc"
	"system1/platform/internal/auth"
	"system1/platform/internal/httpx"
	"system1/platform/internal/testutil"
	"system1/platform/s1-dialogs/access"
	"system1/platform/s1-dialogs/handler"
	"system1/platform/s1-dialogs/service"
	"system1/platform/s1-dialogs/store/sqlc"
)

var created = time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC)

// fakeQueries подменяет базу: отдаёт заданные строки, запоминает параметры записей, err возвращает каждый запрос.
type fakeQueries struct {
	sqlc.Querier
	err            error
	calls          int
	role           string
	serviceVisible bool

	serviceClient  *sqlc.GetServiceClientRow
	newClient      *sqlc.CreateClientParams
	client         *sqlc.DialogsClient
	updatedClient  *sqlc.UpdateClientParams
	serviceClients []sqlc.ListServiceClientsRow
	listClients    *sqlc.ListServiceClientsParams
	countClients   *sqlc.CountServiceClientsParams

	clientExists  bool
	serviceExists bool
	dialog        *sqlc.DialogsDialog
	newDialog     *sqlc.CreateDialogParams
	dialogClients []uuid.UUID
	dialogs       []sqlc.ListDialogsRow
	listDialogs   *sqlc.ListDialogsParams
	countDialogs  *sqlc.CountDialogsParams
	removed       []uuid.UUID

	participant *sqlc.GetParticipantStatusRow
	blocked     bool
	restricted  bool
	existing    *sqlc.DialogsMessage
	newMessage  *sqlc.CreateMessageParams
	touched     bool

	message        *sqlc.DialogsMessage
	messageService uuid.UUID
	messages       []sqlc.DialogsMessage
	listMessages   *sqlc.ListMessagesParams
	countMessages  *sqlc.CountMessagesParams
	sender         sqlc.GetSenderStatusRow
	earlier        bool
	skipped        bool
	markRows       int64
	delivery       *sqlc.SetMessageDeliveryParams
	deliveryRows   int64
}

func (f *fakeQueries) GetUserRole(context.Context, uuid.UUID) (string, error) {
	return f.role, nil
}

func (f *fakeQueries) CanUserSeeService(context.Context, accesssqlc.CanUserSeeServiceParams) (bool, error) {
	return f.serviceVisible, nil
}

func (f *fakeQueries) call() error {
	f.calls++
	return f.err
}

func (f *fakeQueries) GetServiceClient(_ context.Context, arg sqlc.GetServiceClientParams) (sqlc.GetServiceClientRow, error) {
	if err := f.call(); err != nil {
		return sqlc.GetServiceClientRow{}, err
	}
	if f.serviceClient == nil || f.serviceClient.ClientID != arg.ClientID || f.serviceClient.ServiceID != arg.ServiceID {
		return sqlc.GetServiceClientRow{}, pgx.ErrNoRows
	}
	return *f.serviceClient, nil
}

func (f *fakeQueries) ListServiceClients(_ context.Context, arg sqlc.ListServiceClientsParams) ([]sqlc.ListServiceClientsRow, error) {
	f.listClients = &arg
	return f.serviceClients, f.call()
}

func (f *fakeQueries) CountServiceClients(_ context.Context, arg sqlc.CountServiceClientsParams) (int64, error) {
	f.countClients = &arg
	return int64(len(f.serviceClients)), f.call()
}

func (f *fakeQueries) CreateClient(_ context.Context, arg sqlc.CreateClientParams) (sqlc.DialogsClient, error) {
	if err := f.call(); err != nil {
		return sqlc.DialogsClient{}, err
	}
	f.newClient = &arg
	return sqlc.DialogsClient{
		ID:          uuid.New(),
		Created:     created,
		DisplayName: arg.DisplayName,
		Language:    arg.Language,
		Phone:       arg.Phone,
		Email:       arg.Email,
	}, nil
}

func (f *fakeQueries) UpdateClient(_ context.Context, arg sqlc.UpdateClientParams) (sqlc.DialogsClient, error) {
	if err := f.call(); err != nil {
		return sqlc.DialogsClient{}, err
	}
	if f.client == nil || f.client.ID != arg.ID {
		return sqlc.DialogsClient{}, pgx.ErrNoRows
	}
	f.updatedClient = &arg
	return sqlc.DialogsClient{
		ID:          arg.ID,
		Created:     f.client.Created,
		DisplayName: arg.DisplayName,
		Language:    arg.Language,
		Phone:       arg.Phone,
		Email:       arg.Email,
	}, nil
}

func (f *fakeQueries) SetServiceClientBlocked(_ context.Context, arg sqlc.SetServiceClientBlockedParams) (int64, error) {
	if err := f.call(); err != nil {
		return 0, err
	}
	if f.serviceClient == nil || f.serviceClient.ClientID != arg.ClientID || f.serviceClient.ServiceID != arg.ServiceID {
		return 0, nil
	}
	f.serviceClient.Blocked = arg.Blocked
	return 1, nil
}

func (f *fakeQueries) ClientExists(_ context.Context, _ uuid.UUID) (bool, error) {
	return f.clientExists, f.call()
}

func (f *fakeQueries) ServiceExists(_ context.Context, _ uuid.UUID) (bool, error) {
	return f.serviceExists, f.call()
}

func (f *fakeQueries) CreateServiceClient(_ context.Context, _ sqlc.CreateServiceClientParams) error {
	return f.call()
}

func (f *fakeQueries) LockServiceClient(_ context.Context, arg sqlc.LockServiceClientParams) (sqlc.DialogsServiceClient, error) {
	return sqlc.DialogsServiceClient{ServiceID: arg.ServiceID, ClientID: arg.ClientID}, f.call()
}

func (f *fakeQueries) FindPrivateDialog(_ context.Context, _ sqlc.FindPrivateDialogParams) (sqlc.DialogsDialog, error) {
	if err := f.call(); err != nil {
		return sqlc.DialogsDialog{}, err
	}
	if f.dialog == nil {
		return sqlc.DialogsDialog{}, pgx.ErrNoRows
	}
	return *f.dialog, nil
}

func (f *fakeQueries) GetDialogByID(_ context.Context, id uuid.UUID) (sqlc.DialogsDialog, error) {
	if err := f.call(); err != nil {
		return sqlc.DialogsDialog{}, err
	}
	if f.dialog == nil || f.dialog.ID != id {
		return sqlc.DialogsDialog{}, pgx.ErrNoRows
	}
	return *f.dialog, nil
}

func (f *fakeQueries) GetDialog(_ context.Context, arg sqlc.GetDialogParams) (sqlc.DialogsDialog, error) {
	if err := f.call(); err != nil {
		return sqlc.DialogsDialog{}, err
	}
	if f.dialog == nil || f.dialog.ID != arg.ID || f.dialog.ServiceID != arg.ServiceID {
		return sqlc.DialogsDialog{}, pgx.ErrNoRows
	}
	return *f.dialog, nil
}

func (f *fakeQueries) ListDialogs(_ context.Context, arg sqlc.ListDialogsParams) ([]sqlc.ListDialogsRow, error) {
	f.listDialogs = &arg
	return f.dialogs, f.call()
}

func (f *fakeQueries) CountDialogs(_ context.Context, arg sqlc.CountDialogsParams) (int64, error) {
	f.countDialogs = &arg
	return int64(len(f.dialogs)), f.call()
}

func (f *fakeQueries) CreateDialog(_ context.Context, arg sqlc.CreateDialogParams) (sqlc.DialogsDialog, error) {
	if err := f.call(); err != nil {
		return sqlc.DialogsDialog{}, err
	}
	f.newDialog = &arg
	return sqlc.DialogsDialog{ID: uuid.New(), Created: created, ServiceID: arg.ServiceID, Type: arg.Type, Status: "active"}, nil
}

func (f *fakeQueries) AddDialogClient(_ context.Context, arg sqlc.AddDialogClientParams) error {
	if err := f.call(); err != nil {
		return err
	}
	f.dialogClients = append(f.dialogClients, arg.ClientID)
	return nil
}

func (f *fakeQueries) ListDialogClientIDs(_ context.Context, _ uuid.UUID) ([]uuid.UUID, error) {
	return f.dialogClients, f.call()
}

func (f *fakeQueries) RemoveDialogs(_ context.Context, ids []uuid.UUID) error {
	f.removed = ids
	return f.call()
}

func (f *fakeQueries) RemoveDialog(_ context.Context, arg sqlc.RemoveDialogParams) (int64, error) {
	if err := f.call(); err != nil {
		return 0, err
	}
	if f.dialog == nil || f.dialog.ID != arg.ID || f.dialog.ServiceID != arg.ServiceID || f.dialog.Removed {
		return 0, nil
	}
	f.dialog.Removed = true
	return 1, nil
}

func (f *fakeQueries) SetDialogStatus(_ context.Context, arg sqlc.SetDialogStatusParams) (int64, error) {
	if err := f.call(); err != nil {
		return 0, err
	}
	if f.dialog == nil || f.dialog.ID != arg.ID || f.dialog.Removed {
		return 0, nil
	}
	f.dialog.Status = arg.Status
	return 1, nil
}

func (f *fakeQueries) LockDialog(_ context.Context, id uuid.UUID) (sqlc.DialogsDialog, error) {
	if err := f.call(); err != nil {
		return sqlc.DialogsDialog{}, err
	}
	if f.dialog == nil || f.dialog.ID != id {
		return sqlc.DialogsDialog{}, pgx.ErrNoRows
	}
	return *f.dialog, nil
}

func (f *fakeQueries) GetParticipantStatus(_ context.Context, _ sqlc.GetParticipantStatusParams) (sqlc.GetParticipantStatusRow, error) {
	if err := f.call(); err != nil {
		return sqlc.GetParticipantStatusRow{}, err
	}
	if f.participant == nil {
		return sqlc.GetParticipantStatusRow{}, pgx.ErrNoRows
	}
	return *f.participant, nil
}

func (f *fakeQueries) HasBlockedOrRestrictedClients(_ context.Context, _ sqlc.HasBlockedOrRestrictedClientsParams) (sqlc.HasBlockedOrRestrictedClientsRow, error) {
	return sqlc.HasBlockedOrRestrictedClientsRow{HasBlockedClient: f.blocked, HasRestrictedClient: f.restricted}, f.call()
}

func (f *fakeQueries) FindInboundMessage(_ context.Context, _ sqlc.FindInboundMessageParams) (sqlc.DialogsMessage, error) {
	if err := f.call(); err != nil {
		return sqlc.DialogsMessage{}, err
	}
	if f.existing == nil {
		return sqlc.DialogsMessage{}, pgx.ErrNoRows
	}
	return *f.existing, nil
}

func (f *fakeQueries) CreateMessage(_ context.Context, arg sqlc.CreateMessageParams) (sqlc.DialogsMessage, error) {
	if err := f.call(); err != nil {
		return sqlc.DialogsMessage{}, err
	}
	f.newMessage = &arg
	return sqlc.DialogsMessage{
		ID:               uuid.New(),
		Created:          created,
		DialogID:         arg.DialogID,
		ClientID:         arg.ClientID,
		Direction:        arg.Direction,
		Text:             arg.Text,
		FileIds:          arg.FileIds,
		Buttons:          arg.Buttons,
		ExternalID:       arg.ExternalID,
		SentAt:           arg.SentAt,
		DeliveryStatus:   arg.DeliveryStatus,
		ProcessingStatus: arg.ProcessingStatus,
	}, nil
}

func (f *fakeQueries) TouchDialogLastMessage(_ context.Context, _ uuid.UUID) error {
	f.touched = true
	return f.call()
}

func (f *fakeQueries) GetMessage(_ context.Context, arg sqlc.GetMessageParams) (sqlc.DialogsMessage, error) {
	if err := f.call(); err != nil {
		return sqlc.DialogsMessage{}, err
	}
	if f.message == nil || f.message.ID != arg.ID || f.messageService != arg.ServiceID {
		return sqlc.DialogsMessage{}, pgx.ErrNoRows
	}
	return *f.message, nil
}

func (f *fakeQueries) ListMessages(_ context.Context, arg sqlc.ListMessagesParams) ([]sqlc.DialogsMessage, error) {
	f.listMessages = &arg
	return f.messages, f.call()
}

func (f *fakeQueries) CountMessages(_ context.Context, arg sqlc.CountMessagesParams) (int64, error) {
	f.countMessages = &arg
	return int64(len(f.messages)), f.call()
}

func (f *fakeQueries) LockInboundMessage(_ context.Context, id uuid.UUID) (sqlc.DialogsMessage, error) {
	if err := f.call(); err != nil {
		return sqlc.DialogsMessage{}, err
	}
	if f.message == nil || f.message.ID != id {
		return sqlc.DialogsMessage{}, pgx.ErrNoRows
	}
	return *f.message, nil
}

func (f *fakeQueries) GetSenderStatus(_ context.Context, _ sqlc.GetSenderStatusParams) (sqlc.GetSenderStatusRow, error) {
	return f.sender, f.call()
}

func (f *fakeQueries) HasEarlierUnprocessedMessage(_ context.Context, _ uuid.UUID) (bool, error) {
	return f.earlier, f.call()
}

func (f *fakeQueries) SetMessageProcessing(_ context.Context, _ uuid.UUID) (sqlc.DialogsMessage, error) {
	if err := f.call(); err != nil {
		return sqlc.DialogsMessage{}, err
	}
	msg := *f.message
	msg.ProcessingStatus = ptr("processing")
	return msg, nil
}

func (f *fakeQueries) SetMessageProcessed(_ context.Context, _ uuid.UUID) error {
	f.skipped = true
	return f.call()
}

func (f *fakeQueries) MarkInboundMessageProcessed(_ context.Context, _ uuid.UUID) (int64, error) {
	return f.markRows, f.call()
}

func (f *fakeQueries) SetMessageDelivery(_ context.Context, arg sqlc.SetMessageDeliveryParams) (int64, error) {
	f.delivery = &arg
	return f.deliveryRows, f.call()
}

// fakeTx выполняет fn сразу на фейке базы, без настоящей транзакции.
func fakeTx(q *fakeQueries) service.Tx {
	return func(_ context.Context, fn func(q sqlc.Querier) error) error {
		return fn(q)
	}
}

type published struct {
	queue string
	body  string
}

// fakePublisher запоминает отправленные в RabbitMQ сообщения.
type fakePublisher struct {
	msgs []published
	err  error
}

func (f *fakePublisher) Publish(_ context.Context, queue, _ string, body []byte) error {
	if f.err != nil {
		return f.err
	}
	f.msgs = append(f.msgs, published{queue: queue, body: string(body)})
	return nil
}

// deps — фейки, через которые тест задаёт окружение и проверяет вызовы.
type deps struct {
	q         *fakeQueries
	publisher *fakePublisher
}

func newDeps() *deps {
	return &deps{q: &fakeQueries{role: "admin", serviceVisible: true}, publisher: &fakePublisher{}}
}

// server собирает Echo со всеми маршрутами dialogs поверх фейков.
func (d *deps) server(t testing.TB) http.Handler {
	log := slog.New(slog.DiscardHandler)
	e := httpx.New(log)
	publicKey, privateKey, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	requireUser := auth.RequireActiveUser(publicKey, sharedaccess.NewUsers(d.q))
	checker := access.NewChecker(sharedaccess.NewChecker(d.q), d.q)
	tx := fakeTx(d.q)
	client := service.NewClient(d.q)
	dialog := service.NewDialog(tx, d.q)
	message := service.NewMessage(tx, d.q, d.publisher, log)
	dialogsroutes.RouteClientAPI(e, handler.NewClient(checker, client), requireUser)
	dialogsroutes.RouteDialogAPI(e, handler.NewDialog(checker, dialog), requireUser)
	dialogsroutes.RouteMessageAPI(e, handler.NewMessage(checker, message), requireUser)
	dialogsroutes.RouteInternalAPI(e, handler.NewInternal(client, dialog, message))
	return testutil.WithToken(e, testutil.SignToken(t, privateKey, uuid.New()))
}

func ptr[T any](v T) *T {
	return &v
}
