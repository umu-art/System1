package messenger

import "fmt"

type Adapters map[string]Adapter

func (a Adapters) Find(platform string) (Adapter, error) {
	adapter, ok := a[platform]
	if !ok {
		return nil, fmt.Errorf("no adapter for platform %s", platform)
	}
	return adapter, nil
}
