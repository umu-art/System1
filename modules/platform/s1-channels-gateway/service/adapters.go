package service

import (
	"fmt"

	"system1/platform/s1-channels-gateway/messenger"
)

type Adapters map[string]messenger.Adapter

func (a Adapters) get(platform string) (messenger.Adapter, error) {
	adapter, ok := a[platform]
	if !ok {
		return nil, fmt.Errorf("no adapter for platform %s", platform)
	}
	return adapter, nil
}
