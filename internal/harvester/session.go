package harvester

import (
	"bufio"
	"database/sql"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	_ "modernc.org/sqlite"
)

func openSessionDB(path string) (*sql.DB, error) {
	path = filepath.ToSlash(path)
	if runtime.GOOS == "windows" && !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	uri := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro"}
	return sql.Open("sqlite", uri.String())
}

func fileURIPath(value string) string {
	uri, err := url.Parse(value)
	if err != nil || uri.Scheme != "file" {
		return ""
	}
	path := uri.Path
	if uri.Host != "" && !strings.EqualFold(uri.Host, "localhost") {
		if runtime.GOOS != "windows" {
			return ""
		}
		path = "//" + uri.Host + path
	} else if runtime.GOOS == "windows" && len(path) >= 3 && path[0] == '/' && path[2] == ':' {
		path = path[1:]
	}
	return filepath.FromSlash(path)
}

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

func findGitRoot(dir string) string {
	if !filepath.IsAbs(dir) {
		abs, err := filepath.Abs(dir)
		if err == nil {
			dir = abs
		}
	}
	cmd := exec.Command("git", "rev-parse", "--show-toplevel")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	root := strings.TrimSpace(string(out))
	if root != "" {
		return filepath.Clean(root)
	}
	return ""
}

func workspaceMatches(sessionDir, targetDir string) bool {
	if sessionDir == "" || targetDir == "" {
		return false
	}
	if sameWorkspace(sessionDir, targetDir) {
		return true
	}
	rootA := findGitRoot(sessionDir)
	rootB := findGitRoot(targetDir)
	if rootA != "" && rootB != "" && sameWorkspace(rootA, rootB) {
		return true
	}
	return false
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
