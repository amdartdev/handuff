package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"handuff/internal/clipboard"
	"handuff/pkg/handuff"
)

const (
	trayCallback      = 0x8001 // WM_APP + 1
	wmClose           = 0x0010
	wmNull            = 0
	wmContextMenu     = 0x007b
	wmLeftButtonUp    = 0x0202
	wmRightButtonUp   = 0x0205
	ninSelect         = 0x0400
	ninKeySelect      = 0x0401
	nimAdd            = 0
	nimModify         = 1
	nimDelete         = 2
	nimSetVersion     = 4
	nifMessage        = 1
	nifIcon           = 2
	nifTip            = 4
	nifInfo           = 0x10
	nifShowTip        = 0x80
	notifyIconVersion = 4
	niifInfo          = 1
	niifWarning       = 2
	niifError         = 3
	mfGrayed          = 1
	mfPopup           = 0x10
	mfSeparator       = 0x800
	tpmRightButton    = 2
	tpmNoNotify       = 0x80
	tpmReturnCmd      = 0x100
	copyCommand       = 1
	exitCommand       = 2
	copyProviderBase  = 100
)

var (
	trayUser32            = windows.NewLazySystemDLL("user32.dll")
	trayKernel32          = windows.NewLazySystemDLL("kernel32.dll")
	shellNotifyIcon       = windows.NewLazySystemDLL("shell32.dll").NewProc("Shell_NotifyIconW")
	getModuleHandle       = trayKernel32.NewProc("GetModuleHandleW")
	registerClass         = trayUser32.NewProc("RegisterClassExW")
	unregisterClass       = trayUser32.NewProc("UnregisterClassW")
	registerWindowMessage = trayUser32.NewProc("RegisterWindowMessageW")
	createWindow          = trayUser32.NewProc("CreateWindowExW")
	destroyWindow         = trayUser32.NewProc("DestroyWindow")
	defWindowProc         = trayUser32.NewProc("DefWindowProcW")
	getMessage            = trayUser32.NewProc("GetMessageW")
	dispatchMessage       = trayUser32.NewProc("DispatchMessageW")
	postMessage           = trayUser32.NewProc("PostMessageW")
	postQuitMessage       = trayUser32.NewProc("PostQuitMessage")
	loadIcon              = trayUser32.NewProc("LoadIconW")
	createPopupMenu       = trayUser32.NewProc("CreatePopupMenu")
	appendMenu            = trayUser32.NewProc("AppendMenuW")
	destroyMenu           = trayUser32.NewProc("DestroyMenu")
	getCursorPos          = trayUser32.NewProc("GetCursorPos")
	setForegroundWindow   = trayUser32.NewProc("SetForegroundWindow")
	trackPopupMenu        = trayUser32.NewProc("TrackPopupMenu")
)

type trayPoint struct{ X, Y int32 }

type trayMessage struct {
	HWND           uintptr
	Message        uint32
	WParam, LParam uintptr
	Time           uint32
	Point          trayPoint
	Private        uint32
}

type trayWindowClass struct {
	Size, Style                        uint32
	WindowProc                         uintptr
	ClassExtra, WindowExtra            int32
	Instance, Icon, Cursor, Background uintptr
	MenuName, ClassName                *uint16
	SmallIcon                          uintptr
}

type trayIconData struct {
	Size                uint32
	Window              uintptr
	ID, Flags, Callback uint32
	Icon                uintptr
	Tip                 [128]uint16
	State, StateMask    uint32
	Info                [256]uint16
	Version             uint32
	InfoTitle           [64]uint16
	InfoFlags           uint32
	GUID                windows.GUID
	BalloonIcon         uintptr
}

type trayApp struct {
	service                      handuff.Service
	workspace, target            string
	window, icon, taskbarCreated uintptr
	exit, modernEvents           bool
	refreshing, copying          atomic.Bool
	status                       atomic.Pointer[handuff.SessionStatus]
	cancelWatcher                context.CancelFunc
}

func runTray(service handuff.Service, workspace, target string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	app := &trayApp{service: service, workspace: workspace, target: target}
	instance, _, err := getModuleHandle.Call(0)
	if instance == 0 {
		return fmt.Errorf("get application module: %w", err)
	}
	app.icon, _, err = loadIcon.Call(0, 32512) // IDI_APPLICATION
	if app.icon == 0 {
		return fmt.Errorf("load tray icon: %w", err)
	}
	app.taskbarCreated, _, _ = registerWindowMessage.Call(uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("TaskbarCreated"))))
	name := windows.StringToUTF16Ptr("HanduffTrayWindow")
	class := trayWindowClass{
		Size: uint32(unsafe.Sizeof(trayWindowClass{})), Instance: instance,
		WindowProc: windows.NewCallback(app.windowProc), ClassName: name,
	}
	atom, _, err := registerClass.Call(uintptr(unsafe.Pointer(&class)))
	if atom == 0 {
		return fmt.Errorf("register tray window: %w", err)
	}
	defer func() { unregisterClass.Call(uintptr(unsafe.Pointer(name)), instance) }()
	app.window, _, err = createWindow.Call(0, uintptr(unsafe.Pointer(name)), 0, 0, 0, 0, 0, 0, 0, 0, instance, 0)
	if app.window == 0 {
		return fmt.Errorf("create tray window: %w", err)
	}
	defer destroyWindow.Call(app.window)
	if !app.addIcon() {
		return fmt.Errorf("add notification-area icon")
	}
	defer app.notify(nimDelete, app.iconData())

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.cancelWatcher = cancel

	fmt.Fprintf(os.Stdout, "Handuff tray is active for %s.\nMonitoring active AI & usage limits. Choose Exit from the tray menu to stop it.\n", workspace)
	app.startWatcher(ctx)

	for !app.exit {
		var message trayMessage
		result, _, err := getMessage.Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0)
		switch int32(result) {
		case -1:
			return fmt.Errorf("read tray message: %w", err)
		case 0:
			return nil
		}
		dispatchMessage.Call(uintptr(unsafe.Pointer(&message)))
	}
	return nil
}

func (app *trayApp) iconData() trayIconData {
	return trayIconData{Size: uint32(unsafe.Sizeof(trayIconData{})), Window: app.window, ID: 1}
}

func (app *trayApp) notify(operation uintptr, data trayIconData) bool {
	result, _, _ := shellNotifyIcon.Call(operation, uintptr(unsafe.Pointer(&data)))
	return result != 0
}

func (app *trayApp) addIcon() bool {
	data := app.iconData()
	data.Flags = nifMessage | nifIcon | nifTip | nifShowTip
	data.Callback, data.Icon = trayCallback, app.icon
	copy(data.Tip[:len(data.Tip)-1], windows.StringToUTF16("Handuff · "+filepath.Base(app.workspace)))
	if !app.notify(nimAdd, data) {
		return false
	}
	data.Version = notifyIconVersion
	app.modernEvents = app.notify(nimSetVersion, data)
	return true
}

func (app *trayApp) updateTooltip(status *handuff.SessionStatus) {
	data := app.iconData()
	data.Flags = nifTip | nifShowTip
	tip := "Handuff · " + filepath.Base(app.workspace)
	if status != nil && status.ActiveSession != nil && status.ActiveSession.Harness != "" {
		harness := status.ActiveSession.Harness
		if len(status.UsageLimits) > 0 {
			warn := ""
			if status.UsageLimits[0].IsCritical() {
				warn = " 🚨"
			} else if status.UsageLimits[0].IsApproaching() {
				warn = " ⚠️"
			}
			tip = fmt.Sprintf("Handuff · %s: %.1f%% used%s · %s", harness, status.UsageLimits[0].UsedPercent, warn, filepath.Base(app.workspace))
		} else if status.ActiveSession.TokenBurn > 0 {
			tip = fmt.Sprintf("Handuff · %s (%d tokens) · %s", harness, status.ActiveSession.TokenBurn, filepath.Base(app.workspace))
		} else {
			tip = fmt.Sprintf("Handuff · %s · %s", harness, filepath.Base(app.workspace))
		}
	}
	if len(tip) > 127 {
		tip = tip[:127]
	}
	copy(data.Tip[:len(data.Tip)-1], windows.StringToUTF16(tip))
	app.notify(nimModify, data)
}

func (app *trayApp) notifyTakeover(harness string, status *handuff.SessionStatus) {
	data := app.iconData()
	data.Flags, data.InfoFlags = nifInfo, niifInfo
	displayHarness := strings.ToUpper(harness[:1]) + harness[1:]
	title := fmt.Sprintf("Handuff: %s Active", displayHarness)
	detail := fmt.Sprintf("%s is now the active agent in %s.", displayHarness, filepath.Base(app.workspace))
	if len(status.UsageLimits) > 0 {
		detail = fmt.Sprintf("%s active: %.1f%% quota used (%s).", displayHarness, status.UsageLimits[0].UsedPercent, status.UsageLimits[0].Window)
	} else if status.ActiveSession != nil && status.ActiveSession.TokenBurn > 0 {
		detail = fmt.Sprintf("%s active: %d tokens burned.", displayHarness, status.ActiveSession.TokenBurn)
		if status.ActiveSession.CostEstUSD > 0 {
			detail += fmt.Sprintf(" Blended cost illustration: ~$%.3f.", status.ActiveSession.CostEstUSD)
		}
	}
	if len(title) > 63 {
		title = title[:63]
	}
	if len(detail) > 255 {
		detail = detail[:255]
	}
	copy(data.InfoTitle[:len(data.InfoTitle)-1], windows.StringToUTF16(title))
	copy(data.Info[:len(data.Info)-1], windows.StringToUTF16(detail))
	app.notify(nimModify, data)
}

func (app *trayApp) notifyRateLimit(harness string, limit handuff.UsageLimit, severity string) {
	data := app.iconData()
	data.Flags = nifInfo
	if severity == "CRITICAL" {
		data.InfoFlags = niifError
	} else {
		data.InfoFlags = niifWarning
	}
	displayHarness := harness
	if len(displayHarness) > 0 {
		displayHarness = strings.ToUpper(displayHarness[:1]) + displayHarness[1:]
	}
	title := fmt.Sprintf("Handuff: %s Quota %s (%.1f%%)", displayHarness, severity, limit.UsedPercent)
	detail := fmt.Sprintf("%s has used %.1f%% of its %s quota. Consider handing off soon!", displayHarness, limit.UsedPercent, limit.Window)
	if !limit.ResetsAt.IsZero() && time.Now().Before(limit.ResetsAt) {
		format := "15:04 MST"
		detail = fmt.Sprintf("%s has used %.1f%% of its %s quota (resets at %s). Switch agent soon!", displayHarness, limit.UsedPercent, limit.Window, limit.ResetsAt.Local().Format(format))
	}
	if len(title) > 63 {
		title = title[:63]
	}
	if len(detail) > 255 {
		detail = detail[:255]
	}
	copy(data.InfoTitle[:len(data.InfoTitle)-1], windows.StringToUTF16(title))
	copy(data.Info[:len(data.Info)-1], windows.StringToUTF16(detail))
	app.notify(nimModify, data)
}

func (app *trayApp) startWatcher(ctx context.Context) {
	go func() {
		timer := time.NewTimer(0)
		defer timer.Stop()
		var lastHarness string
		var initialized bool
		type warning struct {
			threshold float64
			reset     time.Time
		}
		warnedLimits := make(map[[2]string]warning)

		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				timer.Reset(5 * time.Second)
				if !app.refreshing.CompareAndSwap(false, true) {
					continue
				}
				status, err := app.service.GetStatus(ctx, app.workspace)
				app.refreshing.Store(false)
				if err != nil {
					continue
				}
				app.status.Store(status)
				app.updateTooltip(status)

				currentHarness := ""
				if status.ActiveSession != nil {
					currentHarness = status.ActiveSession.Harness
				}

				if initialized && currentHarness != "" && currentHarness != lastHarness {
					app.notifyTakeover(currentHarness, status)
				}

				// Each provider window has its own threshold and reset.
				now := time.Now()
				for _, limit := range status.UsageLimits {
					key := [2]string{limit.Bucket, limit.Window}
					if !limit.ResetsAt.IsZero() && !now.Before(limit.ResetsAt) {
						delete(warnedLimits, key)
						continue
					}
					prev := warnedLimits[key]
					if !prev.reset.Equal(limit.ResetsAt) {
						prev.threshold = 0
					}
					if limit.UsedPercent >= 90.0 {
						if prev.threshold < 90.0 {
							warnedLimits[key] = warning{90, limit.ResetsAt}
							app.notifyRateLimit(currentHarness, limit, "CRITICAL")
						}
					} else if limit.UsedPercent >= 80.0 {
						if prev.threshold < 80.0 {
							warnedLimits[key] = warning{80, limit.ResetsAt}
							app.notifyRateLimit(currentHarness, limit, "WARNING")
						}
					} else {
						delete(warnedLimits, key)
					}
				}

				if currentHarness != "" {
					lastHarness = currentHarness
					initialized = true
				}
			}
		}
	}()
}

func (app *trayApp) windowProc(hwnd uintptr, message uint32, wParam, lParam uintptr) uintptr {
	switch message {
	case trayCallback:
		event := uint16(lParam)
		if app.modernEvents {
			if event == wmContextMenu || event == ninSelect || event == ninKeySelect {
				app.showMenu(hwnd, wParam)
			}
		} else if event == wmLeftButtonUp || event == wmRightButtonUp {
			app.showMenu(hwnd, 0)
		}
		return 0
	case wmClose:
		app.stop()
		return 0
	}
	if message == uint32(app.taskbarCreated) && message != wmNull && app.window != 0 {
		app.addIcon()
		return 0
	}
	result, _, _ := defWindowProc.Call(hwnd, uintptr(message), wParam, lParam)
	return result
}

func (app *trayApp) stop() {
	if app.cancelWatcher != nil {
		app.cancelWatcher()
	}
	app.exit = true
	postQuitMessage.Call(0)
}

func (app *trayApp) showMenu(hwnd, coordinates uintptr) {
	app.refreshAgent()
	handle, _, _ := createPopupMenu.Call()
	if handle == 0 {
		return
	}
	defer destroyMenu.Call(handle)
	active := "Checking session…"
	activeHarness := ""
	status := app.status.Load()
	if status != nil {
		active = "No matching session"
		if status.ActiveSession != nil {
			activeHarness = status.ActiveSession.Harness
			active = trayProviderLabel(activeHarness)
		}
	}
	addTrayItem(handle, mfGrayed, 0, "Workspace: "+filepath.Base(app.workspace))
	addTrayItem(handle, mfGrayed, 0, "Active agent: "+active)
	if status != nil {
		if status.ActiveSession != nil && status.ActiveSession.TokenBurn > 0 {
			addTrayItem(handle, mfGrayed, 0, fmt.Sprintf("Tokens: %d", status.ActiveSession.TokenBurn))
			if status.ActiveSession.CostEstUSD > 0 {
				addTrayItem(handle, mfGrayed, 0, fmt.Sprintf("Blended cost illustration: ~$%.4f", status.ActiveSession.CostEstUSD))
			}
		}
		for _, line := range usageLimitLines(status.UsageLimits, time.Now()) {
			addTrayItem(handle, mfGrayed, 0, line)
		}
	}
	addTrayItem(handle, mfSeparator, 0, "")
	providers := handuff.SupportedProviders()
	if app.copying.Load() {
		addTrayItem(handle, mfGrayed, copyCommand, "Preparing handoff…")
	} else {
		target := app.resolveTarget()
		targetLabel := trayProviderLabel(target)
		if app.target != "" {
			addTrayItem(handle, 0, copyCommand, "Copy handoff for "+targetLabel)
		} else {
			addTrayItem(handle, 0, copyCommand, "Copy handoff (➔ "+targetLabel+")")
		}
		if len(providers) > 0 {
			if submenu, _, _ := createPopupMenu.Call(); submenu != 0 {
				for i, p := range providers {
					label := p.DisplayName
					if p.ID == activeHarness {
						label += " (active)"
					}
					addTrayItem(submenu, 0, uintptr(copyProviderBase+i), label)
				}
				addTrayItem(handle, mfPopup, submenu, "Copy handoff to")
			}
		}
	}
	addTrayItem(handle, mfSeparator, 0, "")
	addTrayItem(handle, 0, exitCommand, "Exit")
	point := trayPoint{int32(int16(coordinates)), int32(int16(coordinates >> 16))}
	if (point == trayPoint{}) || (point.X == -1 && point.Y == -1) {
		getCursorPos.Call(uintptr(unsafe.Pointer(&point)))
	}
	setForegroundWindow.Call(hwnd)
	selected, _, _ := trackPopupMenu.Call(handle, tpmRightButton|tpmNoNotify|tpmReturnCmd, uintptr(point.X), uintptr(point.Y), 0, hwnd, 0)
	postMessage.Call(hwnd, wmNull, 0, 0)
	switch {
	case selected == copyCommand:
		app.copyHandoff(app.resolveTarget())
	case selected >= copyProviderBase && int(selected-copyProviderBase) < len(providers):
		app.copyHandoff(providers[selected-copyProviderBase].ID)
	case selected == exitCommand:
		app.stop()
	}
}

func addTrayItem(menu, flags, id uintptr, label string) {
	label = strings.ReplaceAll(label, "&", "&&")
	appendMenu.Call(menu, flags, id, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(label))))
}

func (app *trayApp) refreshAgent() {
	if !app.refreshing.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer app.refreshing.Store(false)
		status, err := app.service.GetStatus(context.Background(), app.workspace)
		if err != nil {
			return
		}
		app.status.Store(status)
		app.updateTooltip(status)
	}()
}

func (app *trayApp) resolveTarget() string {
	return resolveTrayTarget(app.target, app.status.Load())
}

func (app *trayApp) copyHandoff(target string) {
	if !app.copying.CompareAndSwap(false, true) {
		return
	}
	if target == "" {
		target = app.resolveTarget()
	}
	go func() {
		defer app.copying.Store(false)
		result, err := app.service.GenerateHandoff(context.Background(), &handuff.HandoffRequest{
			WorkspaceDir: app.workspace, TargetAgent: target,
		})
		if err == nil {
			err = clipboard.WriteAll(result.BriefMarkdown)
		}
		data := app.iconData()
		data.Flags, data.InfoFlags = nifInfo, niifInfo
		title, detail := "Handoff copied for "+trayProviderLabel(target), "Paste the brief into your next agent's chat."
		if err != nil {
			data.InfoFlags = niifError
			title, detail = "Could not copy handoff", err.Error()
			fmt.Fprintln(os.Stderr, "Tray handoff error:", err)
		} else {
			app.refreshAgent()
		}
		copy(data.InfoTitle[:len(data.InfoTitle)-1], windows.StringToUTF16(title))
		copy(data.Info[:len(data.Info)-1], windows.StringToUTF16(detail))
		app.notify(nimModify, data)
	}()
}
