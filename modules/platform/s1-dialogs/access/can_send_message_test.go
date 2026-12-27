package access

import (
	"testing"

	"github.com/stretchr/testify/require"

	dialogsapi "s1_dialogs_api/models"
)

func TestCanSendMessage(t *testing.T) {
	for name, tt := range map[string]struct {
		state SendState
		want  dialogsapi.SendRestriction
	}{
		"обычный диалог":            {SendState{"active", false, false}, ""},
		"клиент заблокировал бота":  {SendState{"client_blocked_bot", false, false}, dialogsapi.SENDRESTRICTION_CLIENT_BLOCKED_BOT},
		"клиент заблокирован":       {SendState{"active", true, false}, dialogsapi.SENDRESTRICTION_CLIENT_BLOCKED},
		"тариф не позволяет":        {SendState{"active", false, true}, dialogsapi.SENDRESTRICTION_CLIENT_RESTRICTED},
		"заблокирован и тариф":      {SendState{"active", true, true}, dialogsapi.SENDRESTRICTION_CLIENT_BLOCKED},
		"заблокировал бота и тариф": {SendState{"client_blocked_bot", false, true}, dialogsapi.SENDRESTRICTION_CLIENT_BLOCKED_BOT},
		"все причины одновременно":  {SendState{"client_blocked_bot", true, true}, dialogsapi.SENDRESTRICTION_CLIENT_BLOCKED_BOT},
	} {
		t.Run(name, func(t *testing.T) {
			canSend, restriction := CanSendMessage(tt.state)

			require.Equal(t, tt.want, restriction)
			require.Equal(t, restriction == "", canSend)
		})
	}
}
