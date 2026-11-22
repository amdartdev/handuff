//go:build !windows && (!darwin || !cgo)

package main

import (
	"errors"
	"runtime"

	"handuff/pkg/handuff"
)

func runTray(handuff.Service, string, string) error {
	if runtime.GOOS == "darwin" {
		return errors.New("the macOS menu-bar companion requires a build with CGO_ENABLED=1")
	}
	return errors.New("the tray companion is available on Windows and macOS")
}
