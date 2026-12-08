package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	dialogsapi "s1_dialogs_api/models"
	filesapi "s1_files_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/testutil"
	"system1/platform/s1-channels-gateway/service"
	"system1/platform/s1-channels-gateway/store/sqlc"
	"system1/platform/s1-channels-gateway/telegram"
)

type bindingKey struct {
	channelID uuid.UUID
	chatID    string
	userID    string
}

// fakeBindings подменяет базу: хранит каналы и связи пользователей с клиентами и диалогами.
type fakeBindings struct {
	sqlc.Querier
	services map[uuid.UUID]uuid.UUID
	bindings map[bindingKey]*sqlc.GetBindingRow
}

func (f *fakeBindings) GetChannel(_ context.Context, id uuid.UUID) (sqlc.GetChannelRow, error) {
	serviceID, ok := f.services[id]
	if !ok {
		return sqlc.GetChannelRow{}, pgx.ErrNoRows
	}
	return sqlc.GetChannelRow{ID: id, ServiceID: serviceID}, nil
}

func (f *fakeBindings) CreateBinding(_ context.Context, arg sqlc.CreateBindingParams) error {
	key := bindingKey{arg.ChannelID, arg.ExternalChatID, arg.ExternalUserID}
	if _, ok := f.bindings[key]; !ok {
		f.bindings[key] = &sqlc.GetBindingRow{ID: uuid.New()}
	}
	return nil
}

func (f *fakeBindings) GetBinding(_ context.Context, arg sqlc.GetBindingParams) (sqlc.GetBindingRow, error) {
	b, ok := f.bindings[bindingKey{arg.ChannelID, arg.ExternalChatID, arg.ExternalUserID}]
	if !ok {
		return sqlc.GetBindingRow{}, pgx.ErrNoRows
	}
	return *b, nil
}

func (f *fakeBindings) SetBindingClient(_ context.Context, arg sqlc.SetBindingClientParams) error {
	f.byID(arg.ID).ClientID = &arg.ClientID
	return nil
}

func (f *fakeBindings) SetBindingDialog(_ context.Context, arg sqlc.SetBindingDialogParams) error {
	f.byID(arg.ID).DialogID = &arg.DialogID
	return nil
}

func (f *fakeBindings) ClearBindingDialog(_ context.Context, arg sqlc.ClearBindingDialogParams) error {
	if b := f.byID(arg.ID); b.DialogID != nil && *b.DialogID == arg.DialogID {
		b.DialogID = nil
	}
	return nil
}

func (f *fakeBindings) byID(id uuid.UUID) *sqlc.GetBindingRow {
	for _, b := range f.bindings {
		if b.ID == id {
			return b
		}
	}
	panic("binding not found")
}

// fakeInboundDialogs подменяет сервис диалогов: запоминает вызовы, отвечает 404 на удалённые диалоги.
type fakeInboundDialogs struct {
	service.Dialogs
	clients    []dialogsapi.CreateClientRequest
	dialogs    []dialogsapi.CreateDialogRequest
	messages   []dialogsapi.CreateMessageRequest
	removed    map[string]bool
	dialogErr  error
	messageErr error
}

func (f *fakeInboundDialogs) CreateClient(_ context.Context, req dialogsapi.CreateClientRequest) (dialogsapi.ClientDto, error) {
	f.clients = append(f.clients, req)
	return dialogsapi.ClientDto{Id: uuid.NewString(), DisplayName: req.DisplayName}, nil
}

func (f *fakeInboundDialogs) CreateDialog(_ context.Context, req dialogsapi.CreateDialogRequest) (dialogsapi.DialogDto, error) {
	if err := f.dialogErr; err != nil {
		f.dialogErr = nil
		return dialogsapi.DialogDto{}, err
	}
	f.dialogs = append(f.dialogs, req)
	return dialogsapi.DialogDto{Id: uuid.NewString()}, nil
}

func (f *fakeInboundDialogs) CreateMessage(_ context.Context, req dialogsapi.CreateMessageRequest) error {
	if f.messageErr != nil {
		return f.messageErr
	}
	if f.removed[req.DialogId] {
		return apperr.NotFound("create message: status 404")
	}
	f.messages = append(f.messages, req)
	return nil
}

// fakeFileURLs подменяет getFile Bot API: ссылка строится из токена и file_id, err — ответ при сбое.
type fakeFileURLs struct {
	service.Telegram
	err error
}

func (f *fakeFileURLs) FileURL(_ context.Context, token, fileID string) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	return "https://files.example/" + token + "/" + fileID, nil
}

// fakeImports подменяет файловый сервис: запоминает импорты, на удалённые диалоги отвечает 422.
type fakeImports struct {
	service.Files
	imports []filesapi.ImportFileRequest
	removed map[string]bool
}

func (f *fakeImports) ImportFile(_ context.Context, req filesapi.ImportFileRequest) (filesapi.FileDto, error) {
	if f.removed[req.DialogId] {
		return filesapi.FileDto{}, apperr.Unprocessable("import file: status 422")
	}
	f.imports = append(f.imports, req)
	return filesapi.FileDto{Id: uuid.NewString()}, nil
}

type inboundEnv struct {
	db        *fakeBindings
	dialogs   *fakeInboundDialogs
	tg        *fakeFileURLs
	files     *fakeImports
	inbound   *service.Inbound
	channelID uuid.UUID
	serviceID uuid.UUID
}

func newInboundEnv() *inboundEnv {
	channelID, serviceID := uuid.New(), uuid.New()
	db := &fakeBindings{services: map[uuid.UUID]uuid.UUID{channelID: serviceID}, bindings: map[bindingKey]*sqlc.GetBindingRow{}}
	dialogs := &fakeInboundDialogs{removed: map[string]bool{}}
	tg := &fakeFileURLs{}
	files := &fakeImports{removed: map[string]bool{}}
	return &inboundEnv{
		db: db, dialogs: dialogs, tg: tg, files: files,
		inbound:   service.NewInbound(db, dialogs, tg, files, testutil.DiscardLog()),
		channelID: channelID, serviceID: serviceID,
	}
}

func (e *inboundEnv) handle(t *testing.T, u telegram.Update) error {
	t.Helper()
	return e.inbound.Handle(t.Context(), e.channelID, "token-1", u)
}

func (e *inboundEnv) binding(t *testing.T) sqlc.GetBindingRow {
	t.Helper()
	b, ok := e.db.bindings[bindingKey{e.channelID, "100", "100"}]
	require.True(t, ok)
	return *b
}

const sentAt = 1764410400

func textUpdate(messageID int64, text string) telegram.Update {
	return telegram.Update{UpdateID: messageID, Message: &telegram.Message{
		MessageID: messageID,
		From:      &telegram.User{ID: 100, FirstName: "Маша", LastName: "Иванова", LanguageCode: "ru"},
		Chat:      telegram.Chat{ID: 100, Type: telegram.ChatPrivate},
		Date:      sentAt,
		Text:      text,
	}}
}

func TestInboundFirstMessageCreatesClientDialogAndMessage(t *testing.T) {
	env := newInboundEnv()

	require.NoError(t, env.handle(t, textUpdate(42, "Привет")))

	require.Equal(t, []dialogsapi.CreateClientRequest{{DisplayName: "Маша Иванова", Language: "ru"}}, env.dialogs.clients)
	b := env.binding(t)
	require.NotNil(t, b.ClientID)
	require.NotNil(t, b.DialogID)
	require.Equal(t, []dialogsapi.CreateDialogRequest{{
		ClientId: b.ClientID.String(), ServiceId: env.serviceID.String(), Type: dialogsapi.DIALOGTYPE_PRIVATE,
	}}, env.dialogs.dialogs)
	require.Equal(t, []dialogsapi.CreateMessageRequest{{
		DialogId:   b.DialogID.String(),
		ClientId:   b.ClientID.String(),
		Direction:  dialogsapi.MESSAGEDIRECTION_INBOUND,
		Text:       "Привет",
		ExternalId: "42",
		SentAt:     time.Unix(sentAt, 0).UTC(),
	}}, env.dialogs.messages)
}

func TestInboundNextMessageOnlySavesMessage(t *testing.T) {
	env := newInboundEnv()

	require.NoError(t, env.handle(t, textUpdate(42, "Привет")))
	require.NoError(t, env.handle(t, textUpdate(43, "Сколько стоит доставка?")))

	require.Len(t, env.dialogs.clients, 1)
	require.Len(t, env.dialogs.dialogs, 1)
	require.Len(t, env.dialogs.messages, 2)
	require.Equal(t, env.dialogs.messages[0].DialogId, env.dialogs.messages[1].DialogId)
}

func TestInboundRetryContinuesFromFailedStep(t *testing.T) {
	env := newInboundEnv()
	env.dialogs.dialogErr = errors.New("connection refused")

	err := env.handle(t, textUpdate(42, "Привет"))
	require.Error(t, err)
	_, permanent := apperr.As(err)
	require.False(t, permanent)

	require.NoError(t, env.handle(t, textUpdate(42, "Привет")))
	require.Len(t, env.dialogs.clients, 1)
	require.Len(t, env.dialogs.dialogs, 1)
	require.Len(t, env.dialogs.messages, 1)
}

func TestInboundRecreatesDialogRemovedByOwner(t *testing.T) {
	env := newInboundEnv()
	require.NoError(t, env.handle(t, textUpdate(42, "Привет")))
	old := env.binding(t).DialogID.String()
	env.dialogs.removed[old] = true

	require.NoError(t, env.handle(t, textUpdate(43, "Я снова тут")))

	require.Len(t, env.dialogs.clients, 1)
	require.Len(t, env.dialogs.dialogs, 2)
	current := env.binding(t).DialogID.String()
	require.NotEqual(t, old, current)
	require.Len(t, env.dialogs.messages, 2)
	require.Equal(t, current, env.dialogs.messages[1].DialogId)
}

func TestInboundSkipsUnsupportedUpdates(t *testing.T) {
	group := textUpdate(42, "Привет")
	group.Message.Chat.Type = "group"
	bot := textUpdate(42, "Привет")
	bot.Message.From.IsBot = true
	noSender := textUpdate(42, "Привет")
	noSender.Message.From = nil

	for name, u := range map[string]telegram.Update{
		"not a message": {UpdateID: 1},
		"group chat":    group,
		"bot sender":    bot,
		"no sender":     noSender,
		"no text":       textUpdate(42, " "),
	} {
		t.Run(name, func(t *testing.T) {
			env := newInboundEnv()

			require.NoError(t, env.handle(t, u))

			require.Empty(t, env.db.bindings)
			require.Empty(t, env.dialogs.clients)
			require.Empty(t, env.dialogs.messages)
		})
	}
}

func TestInboundSkipsRemovedChannel(t *testing.T) {
	env := newInboundEnv()
	delete(env.db.services, env.channelID)

	require.NoError(t, env.handle(t, textUpdate(42, "Привет")))

	require.Empty(t, env.db.bindings)
	require.Empty(t, env.dialogs.clients)
}

func TestInboundReturnsPermanentError(t *testing.T) {
	env := newInboundEnv()
	env.dialogs.messageErr = apperr.Invalid("create message: status 400")

	err := env.handle(t, textUpdate(42, "Привет"))

	ae, ok := apperr.As(err)
	require.True(t, ok)
	require.Equal(t, apperr.KindInvalid, ae.Kind)
}

// fileUpdate — сообщение с файлом и подписью caption.
func fileUpdate(messageID int64, caption string, set func(m *telegram.Message)) telegram.Update {
	u := textUpdate(messageID, "")
	u.Message.Caption = caption
	set(u.Message)
	return u
}

func TestInboundPhotoWithCaption(t *testing.T) {
	env := newInboundEnv()
	u := fileUpdate(42, "Вот чек", func(m *telegram.Message) {
		m.Photo = []telegram.File{{FileID: "small", FileSize: 1000}, {FileID: "large", FileSize: 90000}}
	})

	require.NoError(t, env.handle(t, u))

	dialogID := env.binding(t).DialogID.String()
	require.Equal(t, []filesapi.ImportFileRequest{{
		ServiceId: env.serviceID.String(),
		DialogId:  dialogID,
		Source:    filesapi.FileSource{Url: "https://files.example/token-1/large"},
		Kind:      filesapi.FILEKIND_PHOTO,
	}}, env.files.imports)
	require.Len(t, env.dialogs.messages, 1)
	require.Equal(t, "Вот чек", env.dialogs.messages[0].Text)
	require.Len(t, env.dialogs.messages[0].FileIds, 1)
}

func TestInboundFileKinds(t *testing.T) {
	file := &telegram.File{FileID: "f1", FileSize: 5000, MimeType: "application/pdf", FileName: "price.pdf"}
	for kind, set := range map[filesapi.FileKind]func(m *telegram.Message){
		filesapi.FILEKIND_VIDEO:    func(m *telegram.Message) { m.Video = file },
		filesapi.FILEKIND_AUDIO:    func(m *telegram.Message) { m.Audio = file },
		filesapi.FILEKIND_DOCUMENT: func(m *telegram.Message) { m.Document = file },
	} {
		t.Run(string(kind), func(t *testing.T) {
			env := newInboundEnv()

			require.NoError(t, env.handle(t, fileUpdate(42, "", set)))

			require.Len(t, env.files.imports, 1)
			got := env.files.imports[0]
			require.Equal(t, kind, got.Kind)
			require.Equal(t, "application/pdf", got.MimeType)
			require.Equal(t, "price.pdf", got.Name)
			require.Len(t, env.dialogs.messages, 1)
			require.Empty(t, env.dialogs.messages[0].Text)
			require.Len(t, env.dialogs.messages[0].FileIds, 1)
		})
	}
}

func TestInboundTooLargeFile(t *testing.T) {
	large := func(m *telegram.Message) { m.Document = &telegram.File{FileID: "f1", FileSize: 21 << 20} }

	t.Run("с подписью сохраняется только текст", func(t *testing.T) {
		env := newInboundEnv()

		require.NoError(t, env.handle(t, fileUpdate(42, "Договор", large)))

		require.Empty(t, env.files.imports)
		require.Len(t, env.dialogs.messages, 1)
		require.Equal(t, "Договор", env.dialogs.messages[0].Text)
		require.Empty(t, env.dialogs.messages[0].FileIds)
	})
	t.Run("без подписи пропускается", func(t *testing.T) {
		env := newInboundEnv()

		require.NoError(t, env.handle(t, fileUpdate(42, "", large)))

		require.Empty(t, env.files.imports)
		require.Empty(t, env.db.bindings)
		require.Empty(t, env.dialogs.messages)
	})
}

func TestInboundRecreatesDialogWhenFileImportRejected(t *testing.T) {
	env := newInboundEnv()
	require.NoError(t, env.handle(t, textUpdate(42, "Привет")))
	old := env.binding(t).DialogID.String()
	env.files.removed[old] = true

	require.NoError(t, env.handle(t, fileUpdate(43, "", func(m *telegram.Message) {
		m.Document = &telegram.File{FileID: "f1", FileSize: 5000}
	})))

	current := env.binding(t).DialogID.String()
	require.NotEqual(t, old, current)
	require.Len(t, env.files.imports, 1)
	require.Equal(t, current, env.files.imports[0].DialogId)
	require.Equal(t, current, env.dialogs.messages[1].DialogId)
}

func TestInboundFileURLRejectedIsPermanent(t *testing.T) {
	env := newInboundEnv()
	env.tg.err = &telegram.Error{Method: "getFile", Code: 400, Description: "Bad Request: file is too big"}

	err := env.handle(t, fileUpdate(42, "", func(m *telegram.Message) { m.Document = &telegram.File{FileID: "f1"} }))

	_, permanent := apperr.As(err)
	require.True(t, permanent)
	require.Empty(t, env.dialogs.messages)
}
