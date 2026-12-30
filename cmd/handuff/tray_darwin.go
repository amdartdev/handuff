//go:build darwin && cgo

package main

/*
#cgo LDFLAGS: -framework AppKit
#include <stdint.h>
int runHanduffMenu(uintptr_t handle);
*/
import "C"

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/cgo"
	"strings"
	"sync/atomic"
	"time"

	"handuff/internal/clipboard"
	"handuff/pkg/handuff"
)

func init() {
	// AppKit must run on the process's initial thread.
	runtime.LockOSThread()
}

type macTray struct {
	ctx               context.Context
	service           handuff.Service
	workspace, target string
	status            atomic.Pointer[handuff.SessionStatus]
	feedback          atomic.Pointer[string]
	copying           atomic.Bool
}

func runTray(service handuff.Service, workspace, target string) error {
	workspace, err := filepath.Abs(workspace)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app := &macTray{ctx: ctx, service: service, workspace: workspace, target: target}
	handle := cgo.NewHandle(app)
	defer handle.Delete()
	go app.watchStatus()
	if C.runHanduffMenu(C.uintptr_t(handle)) == 0 {
		return errors.New("could not start the macOS menu-bar companion; run from a signed-in desktop session")
	}
	return nil
}

func (app *macTray) watchStatus() {
	for {
		status, err := app.service.GetStatus(app.ctx, app.workspace)
		if app.ctx.Err() != nil {
			return
		}
		if err != nil {
			status = &handuff.SessionStatus{}
		}
		app.status.Store(status)
		timer := time.NewTimer(5 * time.Second)
		select {
		case <-app.ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

//export handuffMenuStatus
func handuffMenuStatus(handle C.uintptr_t) *C.char {
	app := cgo.Handle(handle).Value().(*macTray)
	rows := []string{"Workspace: " + filepath.Base(app.workspace)}
	status := app.status.Load()
	switch {
	case status == nil:
		rows = append(rows, "Checking session…")
	case status.ActiveSession == nil:
		rows = append(rows, "No matching session")
	default:
		rows = append(rows, "Active agent: "+trayProviderLabel(status.ActiveSession.Harness))
		if status.ActiveSession.TokenBurn > 0 {
			rows = append(rows, fmt.Sprintf("Session tokens: %d", status.ActiveSession.TokenBurn))
		}
		rows = append(rows, usageLimitLines(status.UsageLimits, time.Now())...)
	}
	if feedback := app.feedback.Load(); feedback != nil {
		rows = append(rows, *feedback)
	}
	return C.CString(strings.Join(rows, "\n"))
}

//export handuffMenuIsCopying
func handuffMenuIsCopying(handle C.uintptr_t) C.int {
	if cgo.Handle(handle).Value().(*macTray).copying.Load() {
		return 1
	}
	return 0
}

//export handuffMenuCopy
func handuffMenuCopy(handle C.uintptr_t, target *C.char) {
	app := cgo.Handle(handle).Value().(*macTray)
	if !app.copying.CompareAndSwap(false, true) {
		return
	}
	receivingAgent := C.GoString(target)
	app.feedback.Store(nil)
	go func() {
		defer app.copying.Store(false)
		result, err := app.service.GenerateHandoff(app.ctx, &handuff.HandoffRequest{
			WorkspaceDir: app.workspace, TargetAgent: receivingAgent,
		})
		if err == nil && app.ctx.Err() == nil {
			err = clipboard.WriteAll(result.BriefMarkdown)
		}
		if app.ctx.Err() != nil {
			return
		}
		message := "Handoff copied"
		if err != nil {
			fmt.Fprintln(os.Stderr, "Menu-bar handoff error:", err)
			message = "Could not copy handoff. See terminal for details."
		}
		app.feedback.Store(&message)
	}()
}

//export handuffMenuTarget
func handuffMenuTarget(handle C.uintptr_t) *C.char {
	app := cgo.Handle(handle).Value().(*macTray)
	return C.CString(resolveTrayTarget(app.target, app.status.Load()))
}

//export handuffMenuProviders
func handuffMenuProviders(handle C.uintptr_t) *C.char {
	app := cgo.Handle(handle).Value().(*macTray)
	activeHarness := ""
	if status := app.status.Load(); status != nil && status.ActiveSession != nil {
		activeHarness = status.ActiveSession.Harness
	}
	providers := handuff.SupportedProviders()
	rows := make([]string, 0, len(providers))
	for _, p := range providers {
		label := p.DisplayName
		if p.ID == activeHarness {
			label += " (active)"
		}
		rows = append(rows, p.ID+"\t"+label)
	}
	return C.CString(strings.Join(rows, "\n"))
}
