package max

import (
	"context"
	"errors"
	"time"

	"system1/platform/s1-channels-gateway/messenger"
)

func (a *Adapter) FetchUpdates(context.Context, string, string, time.Duration) (messenger.Updates, error) {
	return messenger.Updates{}, errors.New("max: polling not supported")
}
