package service_test

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	dialogsapi "s1_dialogs_api/models"
	filesapi "s1_files_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/testutil"
	"system1/platform/s1-channels-gateway/messenger"
	"system1/platform/s1-channels-gateway/secret"
	"system1/platform/s1-channels-gateway/service"
	"system1/platform/s1-channels-gateway/store/sqlc"
	"system1/platform/s1-channels-gateway/worker"
)

const inboxToken = "123456789:bot-token"

type inboxDB struct {
	sqlc.Querier
	serviceID uuid.UUID
	token     []byte
	binding   sqlc.GetBindingRow
	cleared   []uuid.UUID
	disabled  []sqlc.DisableChannelParams
}

func (f *inboxDB) GetInboxChannel(_ context.Context, _ uuid.UUID) (sqlc.GetInboxChannelRow, error) {
	return sqlc.GetInboxChannelRow{ServiceID: f.serviceID, Platform: "telegram", Token: f.token}, nil
}

func (f *inboxDB) CreateBinding(_ context.Context, _ sqlc.CreateBindingParams) error {
	return nil
}

func (f *inboxDB) GetBinding(_ context.Context, _ sqlc.GetBindingParams) (sqlc.GetBindingRow, error) {
	return f.binding, nil
}

func (f *inboxDB) SetBindingClient(_ context.Context, arg sqlc.SetBindingClientParams) error {
	f.binding.ClientID = &arg.ClientID
	return nil
}

func (f *inboxDB) SetBindingDialog(_ context.Context, arg sqlc.SetBindingDialogParams) error {
	f.binding.DialogID = &arg.DialogID
	return nil
}

func (f *inboxDB) ClearBindingDialog(_ context.Context, arg sqlc.ClearBindingDialogParams) error {
	f.cleared = append(f.cleared, arg.DialogID)
	f.binding.DialogID = nil
	return nil
}

func (f *inboxDB) DisableChannel(_ context.Context, arg sqlc.DisableChannelParams) error {
	f.disabled = append(f.disabled, arg)
	return nil
}

type inboxDialogs struct {
	service.Dialogs
	clients    []dialogsapi.CreateClientRequest
	dialogs    []uuid.UUID
	messages   []dialogsapi.CreateMessageRequest
	messageErr []error
}

func (f *inboxDialogs) CreateClient(_ context.Context, req dialogsapi.CreateClientRequest) (dialogsapi.ClientDto, error) {
	f.clients = append(f.clients, req)
	return dialogsapi.ClientDto{Id: uuid.NewString()}, nil
}

func (f *inboxDialogs) CreateDialog(_ context.Context, _ dialogsapi.CreateDialogRequest) (dialogsapi.DialogDto, error) {
	id := uuid.New()
	f.dialogs = append(f.dialogs, id)
	return dialogsapi.DialogDto{Id: id.String()}, nil
}

func (f *inboxDialogs) CreateMessage(_ context.Context, req dialogsapi.CreateMessageRequest) error {
	f.messages = append(f.messages, req)
	if len(f.messageErr) == 0 {
		return nil
	}
	err := f.messageErr[0]
	f.messageErr = f.messageErr[1:]
	return err
}

type inboxFiles struct {
	service.Files
	imports []filesapi.ImportFileRequest
}

func (f *inboxFiles) ImportFile(_ context.Context, req filesapi.ImportFileRequest) (filesapi.FileDto, error) {
	f.imports = append(f.imports, req)
	return filesapi.FileDto{Id: "file-1"}, nil
}

type inboxAdapter struct {
	messenger.Adapter
	msg         messenger.Message
	downloadErr error
	downloads   []string
	answered    []string
	answerErr   error
}

func (f *inboxAdapter) AnswerCallback(_ context.Context, token, callbackID string) error {
	f.answered = append(f.answered, token+"/"+callbackID)
	return f.answerErr
}

func (f *inboxAdapter) Parse(_ []byte) (messenger.Message, error) {
	return f.msg, nil
}

func (f *inboxAdapter) DownloadURL(_ context.Context, token, ref string) (string, error) {
	f.downloads = append(f.downloads, token+"/"+ref)
	if f.downloadErr != nil {
		return "", f.downloadErr
	}
	return "https://files.example/" + ref, nil
}

type inboxEnv struct {
	db      *inboxDB
	dialogs *inboxDialogs
	files   *inboxFiles
	adapter *inboxAdapter
	inbox   *service.Inbox
}

func newInboxEnv(t *testing.T, msg messenger.Message) *inboxEnv {
	t.Helper()
	key := make([]byte, 32)
	_, err := rand.Read(key)
	require.NoError(t, err)
	box, err := secret.New(base64.StdEncoding.EncodeToString(key))
	require.NoError(t, err)
	token, err := box.Encrypt(inboxToken)
	require.NoError(t, err)
	env := &inboxEnv{
		db:      &inboxDB{serviceID: uuid.New(), token: token, binding: sqlc.GetBindingRow{ID: uuid.New()}},
		dialogs: &inboxDialogs{},
		files:   &inboxFiles{},
		adapter: &inboxAdapter{msg: msg},
	}
	adapters := messenger.Adapters{"telegram": env.adapter}
	env.inbox = service.NewInbox(env.db, adapters, env.dialogs, env.files, box, testutil.DiscardLog())
	return env
}

func (env *inboxEnv) handle(t *testing.T) error {
	t.Helper()
	return env.inbox.Execute(t.Context(), service.InboxJob{ID: 1, Row: sqlc.ClaimInboxRow{ID: 1, ChannelID: uuid.New(), ExternalChatID: "42", Payload: []byte(`{}`)}})
}

func textMessage() messenger.Message {
	return messenger.Message{
		ExternalChatID:    "42",
		ExternalUserID:    "42",
		DisplayName:       "Маша Иванова",
		Language:          "ru",
		ExternalMessageID: "100",
		SentAt:            time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC),
		Text:              "Привет",
	}
}

func TestHandleNewMessage(t *testing.T) {
	msg := textMessage()
	msg.Files = []messenger.File{{Kind: messenger.KindPhoto, Ref: "photo-1", Name: "cat.jpg"}}
	env := newInboxEnv(t, msg)

	require.NoError(t, env.handle(t))

	require.Equal(t, []dialogsapi.CreateClientRequest{{DisplayName: "Маша Иванова", Language: "ru"}}, env.dialogs.clients)
	require.Len(t, env.dialogs.dialogs, 1)
	dialogID := env.dialogs.dialogs[0].String()
	require.Equal(t, []string{inboxToken + "/photo-1"}, env.adapter.downloads)
	require.Equal(t, []filesapi.ImportFileRequest{{
		ServiceId: env.db.serviceID.String(),
		DialogId:  dialogID,
		Source:    filesapi.FileSource{Url: "https://files.example/photo-1"},
		Kind:      filesapi.FILEKIND_PHOTO,
		Name:      "cat.jpg",
	}}, env.files.imports)
	require.Equal(t, []dialogsapi.CreateMessageRequest{{
		DialogId:   dialogID,
		ClientId:   env.db.binding.ClientID.String(),
		Direction:  dialogsapi.MESSAGEDIRECTION_INBOUND,
		Text:       "Привет",
		FileIds:    []string{"file-1"},
		ExternalId: "100",
		SentAt:     msg.SentAt,
	}}, env.dialogs.messages)
}

func callbackMessage() messenger.Message {
	msg := textMessage()
	msg.ExternalMessageID, msg.Text, msg.CallbackID = "cb-1", "/yes", "cb-1"
	return msg
}

func TestHandleCallbackAnsweredAfterSave(t *testing.T) {
	env := newInboxEnv(t, callbackMessage())

	require.NoError(t, env.handle(t))

	require.Len(t, env.dialogs.messages, 1)
	require.Equal(t, "/yes", env.dialogs.messages[0].Text)
	require.Equal(t, "cb-1", env.dialogs.messages[0].ExternalId)
	require.Equal(t, []string{inboxToken + "/cb-1"}, env.adapter.answered)
}

func TestHandleCallbackAnswerFailureIgnored(t *testing.T) {
	env := newInboxEnv(t, callbackMessage())
	env.adapter.answerErr = errors.New("query is too old")

	require.NoError(t, env.handle(t))

	require.Len(t, env.dialogs.messages, 1)
	require.Len(t, env.adapter.answered, 1)
}

func TestHandleCallbackNotAnsweredWhenNotSaved(t *testing.T) {
	env := newInboxEnv(t, callbackMessage())
	env.dialogs.messageErr = []error{errors.New("dialogs unavailable")}

	require.Error(t, env.handle(t))

	require.Empty(t, env.adapter.answered)
}

func TestHandleTextNotAnswered(t *testing.T) {
	env := newInboxEnv(t, textMessage())

	require.NoError(t, env.handle(t))

	require.Empty(t, env.adapter.answered)
}

func TestHandleDialogRemoved(t *testing.T) {
	env := newInboxEnv(t, textMessage())
	clientID, oldDialogID := uuid.New(), uuid.New()
	env.db.binding.ClientID, env.db.binding.DialogID = &clientID, &oldDialogID
	env.dialogs.messageErr = []error{apperr.NotFound("dialog not found")}

	require.NoError(t, env.handle(t))

	require.Equal(t, []uuid.UUID{oldDialogID}, env.db.cleared)
	require.Len(t, env.dialogs.dialogs, 1)
	require.Len(t, env.dialogs.messages, 2)
	require.Equal(t, oldDialogID.String(), env.dialogs.messages[0].DialogId)
	require.Equal(t, env.dialogs.dialogs[0].String(), env.dialogs.messages[1].DialogId)
	require.Empty(t, env.dialogs.clients)
}

func TestHandleInvalidTokenDisablesChannel(t *testing.T) {
	msg := textMessage()
	msg.Files = []messenger.File{{Kind: messenger.KindDocument, Ref: "doc-1"}}
	env := newInboxEnv(t, msg)
	env.adapter.downloadErr = &messenger.Error{Status: http.StatusUnauthorized, Message: "telegram getFile: Unauthorized"}

	err := env.handle(t)

	var stop *worker.StopError
	require.ErrorAs(t, err, &stop)
	var me *messenger.Error
	require.ErrorAs(t, err, &me)
	require.Equal(t, http.StatusUnauthorized, me.Status)
	require.Len(t, env.db.disabled, 1)
	require.Equal(t, env.db.token, env.db.disabled[0].Token)
	require.Empty(t, env.dialogs.messages)
}

func TestHandleOnlyDroppedFiles(t *testing.T) {
	msg := textMessage()
	msg.Text = ""
	msg.DroppedFiles = 1
	env := newInboxEnv(t, msg)

	require.NoError(t, env.handle(t))

	require.Len(t, env.dialogs.clients, 1)
	require.Len(t, env.dialogs.dialogs, 1)
	require.Equal(t, []dialogsapi.CreateMessageRequest{{
		DialogId:  env.dialogs.dialogs[0].String(),
		Direction: dialogsapi.MESSAGEDIRECTION_OUTBOUND,
		Text:      "Файл слишком большой. Пожалуйста, отправьте файл меньшего размера или ссылку на него.",
	}}, env.dialogs.messages)
}

func TestHandleDroppedFileReplyFailureIgnored(t *testing.T) {
	msg := textMessage()
	msg.DroppedFiles = 1
	env := newInboxEnv(t, msg)
	env.dialogs.messageErr = []error{nil, errors.New("connection refused")}

	require.NoError(t, env.handle(t))

	require.Len(t, env.dialogs.messages, 2)
	require.Equal(t, dialogsapi.MESSAGEDIRECTION_INBOUND, env.dialogs.messages[0].Direction)
	require.Equal(t, dialogsapi.MESSAGEDIRECTION_OUTBOUND, env.dialogs.messages[1].Direction)
}
