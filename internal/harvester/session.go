package harvester

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	_ "modernc.org/sqlite"
)

var (
	gitRootMu    sync.RWMutex
	gitRootCache = make(map[string]string)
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

func stripWindowsExtendedPrefix(path string) string {
	if runtime.GOOS != "windows" {
		return path
	}
	if strings.HasPrefix(path, `\\?\UNC\`) {
		return `\\` + strings.TrimPrefix(path, `\\?\UNC\`)
	}
	return strings.TrimPrefix(path, `\\?\`)
}

func sameWorkspace(path, workspace string) bool {
	path = stripWindowsExtendedPrefix(path)
	workspace = stripWindowsExtendedPrefix(workspace)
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
	dir = stripWindowsExtendedPrefix(dir)
	if dir == "" {
		return ""
	}
	if !filepath.IsAbs(dir) {
		abs, err := filepath.Abs(dir)
		if err == nil {
			dir = abs
		}
	}
	dir = filepath.Clean(dir)
	cacheKey := dir
	if runtime.GOOS == "windows" {
		cacheKey = strings.ToLower(dir)
	}

	gitRootMu.RLock()
	cached, ok := gitRootCache[cacheKey]
	gitRootMu.RUnlock()
	if ok {
		return cached
	}

	curr := dir
	found := ""
	for {
		gitPath := filepath.Join(curr, ".git")
		if _, err := os.Stat(gitPath); err == nil {
			found = curr
			break
		}
		parent := filepath.Dir(curr)
		if parent == curr || parent == "." {
			break
		}
		curr = parent
	}

	gitRootMu.Lock()
	gitRootCache[cacheKey] = found
	gitRootMu.Unlock()
	return found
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

func readJSONLines(ctx context.Context, path string, visit func([]byte) bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return err
		}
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

// vscodeWorkspaceMatches checks whether a VS Code / Cursor workspace.json
// metadata file points to workspaceDir (directly or via a .code-workspace file).
func vscodeWorkspaceMatches(metadata []byte, workspaceDir string) bool {
	var record struct {
		Folder    string `json:"folder"`
		Workspace string `json:"workspace"`
	}
	if json.Unmarshal(metadata, &record) != nil {
		return false
	}
	if workspaceMatches(fileURIPath(record.Folder), workspaceDir) {
		return true
	}
	path := fileURIPath(record.Workspace)
	if path == "" || !strings.EqualFold(filepath.Ext(path), ".code-workspace") {
		return false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var config struct {
		Folders []struct{ Path, URI string }
	}
	if json.Unmarshal(data, &config) != nil {
		return false
	}
	for _, folder := range config.Folders {
		root := fileURIPath(folder.URI)
		if folder.Path != "" {
			root = folder.Path
			if !filepath.IsAbs(root) && (runtime.GOOS != "windows" || filepath.VolumeName(root) == "") {
				root = filepath.Join(filepath.Dir(path), root)
			}
		}
		if workspaceMatches(root, workspaceDir) {
			return true
		}
	}
	return false
}
