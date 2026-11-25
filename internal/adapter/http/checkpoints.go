package httpadapter

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"handuff/internal/harvester"
	"handuff/pkg/handuff"
)

type checkpointSummary struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Workspace  string    `json:"workspace"`
	Branch     string    `json:"branch,omitempty"`
	Commit     string    `json:"commit,omitempty"`
	CapturedAt time.Time `json:"captured_at"`
}

type checkpoint struct {
	checkpointSummary
	Brief string `json:"brief_markdown"`
}

type openedCheckpoint struct {
	checkpoint
	RevisionStatus string `json:"revision_status"`
}

func checkpointWorkspace(path string) string {
	path = filepath.Clean(path)
	if runtime.GOOS == "windows" {
		path = strings.ToLower(path)
	}
	return path
}

func (s *Server) checkpointWorkspaceDir(w http.ResponseWriter) (workspacePath, storage string, ok bool) {
	workspacePath, ok = workspace(w, "")
	if !ok {
		return "", "", false
	}
	root := s.checkpointDir
	if root == "" {
		config, err := os.UserConfigDir()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not locate the local checkpoint directory")
			return "", "", false
		}
		root = filepath.Join(config, "handuff", "checkpoints")
	}
	key := sha256.Sum256([]byte(checkpointWorkspace(workspacePath)))
	return workspacePath, filepath.Join(root, hex.EncodeToString(key[:])), true
}

func (s *Server) handleCheckpoints(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	switch r.Method {
	case http.MethodGet:
		_, dir, ok := s.checkpointWorkspaceDir(w)
		if !ok {
			return
		}
		items, err := listCheckpoints(dir)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not read local checkpoints")
			return
		}
		writeJSON(w, http.StatusOK, items)
	case http.MethodPost:
		s.saveCheckpoint(w, r)
	default:
		w.Header().Set("Allow", "GET, POST")
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) saveCheckpoint(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Name    string                   `json:"name"`
		Handoff *handuff.HandoffResponse `json:"handoff"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10))
	err := decoder.Decode(&input)
	if err == nil {
		if tail := decoder.Decode(new(json.RawMessage)); tail != io.EOF {
			err = tail
			if tail == nil {
				err = errors.New("expected one checkpoint object")
			}
		}
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeError(w, http.StatusRequestEntityTooLarge, "checkpoint request exceeds 128 KiB")
		return
	}
	name := strings.TrimSpace(input.Name)
	handoff := input.Handoff
	if err != nil || name == "" || utf8.RuneCountInString(name) > 100 || strings.ContainsFunc(name, unicode.IsControl) ||
		handoff == nil || handoff.Session == nil || handoff.CapturedAt.IsZero() || strings.TrimSpace(handoff.BriefMarkdown) == "" {
		writeError(w, http.StatusBadRequest, "provide a name of 1 to 100 characters and a generated handoff")
		return
	}
	workspacePath, dir, ok := s.checkpointWorkspaceDir(w)
	if !ok {
		return
	}
	if !filepath.IsAbs(handoff.Session.Workspace) || checkpointWorkspace(handoff.Session.Workspace) != checkpointWorkspace(workspacePath) {
		writeError(w, http.StatusBadRequest, "handoff belongs to a different workspace")
		return
	}
	var idBytes [16]byte
	rand.Read(idBytes[:])
	item := checkpoint{
		checkpointSummary: checkpointSummary{
			ID: hex.EncodeToString(idBytes[:]), Name: name, Workspace: workspacePath,
			Branch: handoff.GitBranch, Commit: handoff.GitCommit, CapturedAt: handoff.CapturedAt,
		},
		Brief: handoff.BriefMarkdown,
	}
	if err := writeCheckpoint(dir, item); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the checkpoint locally")
		return
	}
	writeJSON(w, http.StatusCreated, item.checkpointSummary)
}

func (s *Server) openCheckpoint(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	id := r.PathValue("id")
	if _, err := hex.DecodeString(id); len(id) != 32 || err != nil {
		writeError(w, http.StatusNotFound, "checkpoint not found")
		return
	}
	workspacePath, dir, ok := s.checkpointWorkspaceDir(w)
	if !ok {
		return
	}
	item, err := readCheckpoint(filepath.Join(dir, id+".json"))
	if errors.Is(err, os.ErrNotExist) {
		writeError(w, http.StatusNotFound, "checkpoint not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the local checkpoint")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	branch, commit := harvester.GitRevision(ctx, workspacePath)
	writeJSON(w, http.StatusOK, openedCheckpoint{item, revisionStatus(item.checkpointSummary, branch, commit)})
}

func revisionStatus(saved checkpointSummary, branch, commit string) string {
	if saved.Branch != "" && branch != "" && saved.Branch != branch ||
		saved.Commit != "" && commit != "" && saved.Commit != commit {
		return "changed"
	}
	if saved.Branch == "" || saved.Commit == "" || branch == "" || commit == "" {
		return "unavailable"
	}
	return "unchanged"
}

func writeCheckpoint(dir string, item checkpoint) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".checkpoint-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	encodeErr := json.NewEncoder(file).Encode(item)
	if err := errors.Join(encodeErr, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), filepath.Join(dir, item.ID+".json"))
}

func readCheckpoint(path string) (checkpoint, error) {
	var item checkpoint
	data, err := os.ReadFile(path)
	if err != nil {
		return item, err
	}
	if err := json.Unmarshal(data, &item); err != nil {
		return item, fmt.Errorf("decode checkpoint: %w", err)
	}
	return item, nil
}

func listCheckpoints(dir string) ([]checkpointSummary, error) {
	items := []checkpointSummary{}
	files, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return items, nil
	}
	if err != nil {
		return nil, err
	}
	for _, file := range files {
		if !file.Type().IsRegular() || filepath.Ext(file.Name()) != ".json" {
			continue
		}
		item, err := readCheckpoint(filepath.Join(dir, file.Name()))
		if err != nil {
			return nil, err
		}
		items = append(items, item.checkpointSummary)
	}
	slices.SortFunc(items, func(a, b checkpointSummary) int {
		if order := b.CapturedAt.Compare(a.CapturedAt); order != 0 {
			return order
		}
		return strings.Compare(a.ID, b.ID)
	})
	return items, nil
}
