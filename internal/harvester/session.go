package harvester

import (
	"bufio"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

func sameWorkspace(path, workspace string) bool {
	if !filepath.IsAbs(path) || !filepath.IsAbs(workspace) {
		return false
	}
	path, workspace = filepath.Clean(path), filepath.Clean(workspace)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(path, workspace)
	}
	return path == workspace
}

func readJSONLines(path string, visit func([]byte) bool) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
	for scanner.Scan() {
		if !visit(scanner.Bytes()) {
			break
		}
	}
	return scanner.Err()
}

func appendRecentError(errs []string, message string) []string {
	const maxErrors = 3
	if len(errs) == maxErrors {
		errs = errs[1:]
	}
	return append(errs, message)
}

func nextAction(prompt string) string {
	if prompt == "" {
		return ""
	}
	return "Continue working on: " + prompt
}
