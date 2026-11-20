//go:build !windows

package main

import (
	"errors"

	"handuff/pkg/handuff"
)

func runTray(handuff.Service, string, string) error {
	return errors.New("the tray companion is available on Windows")
}
