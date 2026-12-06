//go:build !presetpreview

package executor

import "errors"

func (r *run) provider(id, kind string, p parameters) (string, error) {
	return "", errors.New("Provider is not connected")
}
