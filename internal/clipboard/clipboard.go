package clipboard

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"time"
	"unicode/utf16"
)

// WriteAll copies the given text to the system clipboard without external CGO dependencies.
func WriteAll(text string) error {
	var cmd *exec.Cmd
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	input := strings.NewReader(text)

	switch runtime.GOOS {
	case "windows":
		cmd = exec.CommandContext(ctx, "clip.exe")
		// clip.exe interprets unmarked input using the console code page.
		cmd.Stdin = bytes.NewReader(encodeWindowsText(text))
	case "darwin":
		cmd = exec.CommandContext(ctx, "pbcopy")
	case "linux":
		// Try wl-copy (Wayland) then fallback to xclip
		if _, err := exec.LookPath("wl-copy"); err == nil {
			cmd = exec.CommandContext(ctx, "wl-copy")
		} else if _, err := exec.LookPath("xclip"); err == nil {
			cmd = exec.CommandContext(ctx, "xclip", "-selection", "clipboard")
		} else {
			return fmt.Errorf("neither wl-copy nor xclip found on system")
		}
	default:
		return fmt.Errorf("unsupported platform: %s", runtime.GOOS)
	}

	if cmd.Stdin == nil {
		cmd.Stdin = input
	}
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	if ctx.Err() != nil {
		return fmt.Errorf("write clipboard: %w", ctx.Err())
	}
	return err
}

func encodeWindowsText(text string) []byte {
	units := utf16.Encode([]rune(text))
	data := make([]byte, 2+len(units)*2)
	binary.LittleEndian.PutUint16(data, 0xFEFF)
	for i, unit := range units {
		binary.LittleEndian.PutUint16(data[2+i*2:], unit)
	}
	return data
}
