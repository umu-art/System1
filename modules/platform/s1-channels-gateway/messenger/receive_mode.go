package messenger

import "fmt"

type ReceiveMode string

const (
	ReceiveWebhook ReceiveMode = "webhook"
	ReceivePolling ReceiveMode = "polling"
)

func (m *ReceiveMode) UnmarshalText(text []byte) error {
	switch mode := ReceiveMode(text); mode {
	case ReceiveWebhook, ReceivePolling:
		*m = mode
		return nil
	}
	return fmt.Errorf("unknown receive mode %q", text)
}

type ReceiveModes map[string]ReceiveMode

func (m ReceiveModes) Platforms(mode ReceiveMode) []string {
	var out []string
	for platform, v := range m {
		if v == mode {
			out = append(out, platform)
		}
	}
	return out
}
