//go:build !darwin

package main

import (
	"errors"

	"github.com/egoist/mygo"
)

func captureScaled(_ *mygo.Window, _, _ int, cb func([]byte, error)) {
	cb(nil, errors.New("shot: scaled capture is macOS only"))
}
