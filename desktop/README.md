# Handuff Companion for Windows

Run the companion from the packaged release directory with handuff.exe next to handuff_desktop.exe. For development, build the Go executable and pass its full path as the first argument to flutter run -d windows --dart-entrypoint-args.

1. Open a supported agent window. In Handuff, refresh the window list, select the window, choose its workspace folder, and link it.
2. Turn on Floating companion in Settings. The button appears when the linked window is foreground, except during fullscreen or minimization. Links last until the linked window closes or the companion quits.
3. Use the floating menu to preview, copy, or view quota. Quick copy follows your saved settings and omits the Git diff by default.
4. Close the main window to keep working in the tray. Use the tray menu to reopen, pause, resume, or quit.

The settings screen shares handoff and recording defaults with the standalone CLI. The floating companion setting belongs to the Windows app, and tray pause is temporary. The companion runs per-workspace loopback daemons and stops its own processes when it quits.

## Build a Windows test package

From the repository root in PowerShell:

```powershell
go build -o handuff.exe ./cmd/handuff
Push-Location desktop
flutter pub get
flutter analyze
flutter test
flutter build windows
Pop-Location
$release = 'desktop/build/windows/x64/runner/Release'
Copy-Item handuff.exe $release
Compress-Archive -Path "$release/*" -DestinationPath 'desktop/build/handuff-windows-test.zip' -Force
```
