//go:build !unix && !windows

package hubserve

import "errors"

var errLocked = errors.New("hub.lock is held")

type fileLock struct{}

// acquire: no file locks here; the LAN port decides (Start).
func acquire(string) (*fileLock, error) { return &fileLock{}, nil }

func (*fileLock) release() {}
