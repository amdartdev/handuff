# Handuff Companion for Windows

Run the companion from the packaged release directory with handuff.exe next to handuff_desktop.exe. For development, build the Go executable and pass its full path as the first argument to flutter run -d windows --dart-entrypoint-args.

1. Open a supported agent window. In Handuff, refresh the window list, select the window, choose its workspace folder, and link it.
2. Turn on Floating companion in Settings. The button appears when the linked window is foreground, except during fullscreen or minimization. Links last until the linked window closes or the companion quits.
3. Use the floating menu to preview, copy, or view quota. Quick copy follows your saved settings and omits the Git diff by default.
4. Close the main window to keep working in the tray. Use the tray menu to reopen, pause, resume, or quit.

The settings screen shares handoff and recording defaults with the standalone CLI. The floating companion setting belongs to the Windows app, and tray pause is temporary. The companion runs per-workspace loopback daemons and stops its own processes when it quits.

## Architecture

- `lib/main.dart` composes the app and injects its dependencies.
- `lib/ui` contains the views and the companion view model. Widgets render state and send user actions to the view model. The view model coordinates settings, selected windows, and handoff commands.
- `lib/model` holds immutable values for preferences, windows, handoffs, and quota. `lib/data` maps the CLI and HTTP payloads to those values and owns the workspace daemon lifecycle.
- `lib/platform` wraps native Windows events, clipboard, and process supervision behind an injected interface. The Win32 tray and overlay remain in the Windows runner.

View-model tests use fake repositories and platforms. Widget tests exercise the settings flow, and decoder tests cover the status payload. This follows [Flutter's app architecture recommendations](https://docs.flutter.dev/app-architecture/recommendations).

## Build a Windows test package

From the repository root in PowerShell:

```powershell
go build -o handuff.exe ./cmd/handuff
Push-Location desktop
flutter pub get
flutter analyze
flutter test
flutter build windows --no-tree-shake-icons
Pop-Location
$release = 'desktop/build/windows/x64/runner/Release'
Copy-Item handuff.exe $release
Compress-Archive -Path "$release/*" -DestinationPath 'desktop/build/handuff-windows-test.zip' -Force
```
