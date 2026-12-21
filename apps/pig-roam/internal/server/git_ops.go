package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/fleet"
)

const gitOpTimeout = 15 * time.Second

type gitPathRequest struct {
	Path string `json:"path"`
	CWD  string `json:"cwd"`
}

type gitCommitRequest struct {
	Message  string `json:"message"`
	StageAll bool   `json:"stageAll"`
	CWD      string `json:"cwd"`
}

type gitLogCommit struct {
	Hash    string `json:"hash"`
	Subject string `json:"subject"`
	Author  string `json:"author"`
	Date    string `json:"date"`
}

func workspaceStatus(ctx context.Context, root string) fleet.GitStatusResult {
	return fleet.GitStatus(ctx, root)
}

func runGitCmd(ctx context.Context, root string, args ...string) (string, error) {
	fullArgs := make([]string, 0, len(args)+6)
	fullArgs = append(fullArgs, "-c", "safe.bareRepository=explicit", "-c", "core.fsmonitor=false", "-C", root)
	fullArgs = append(fullArgs, args...)
	cmd := exec.CommandContext(ctx, "git", fullArgs...)
	configureShellProcessGroup(cmd)
	cmd.WaitDelay = 500 * time.Millisecond
	cmd.Cancel = func() error {
		killShellProcessGroup(cmd)
		return nil
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	killShellProcessGroup(cmd)
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		if msg == "" {
			msg = err.Error()
		}
		return "", errors.New(msg)
	}
	return stdout.String(), nil
}

func hasGitHead(ctx context.Context, root string) bool {
	_, err := runGitCmd(ctx, root, "rev-parse", "--verify", "HEAD")
	return err == nil
}

func isGitWorkTree(ctx context.Context, root string) bool {
	out, err := runGitCmd(ctx, root, "rev-parse", "--is-inside-work-tree")
	return err == nil && strings.TrimSpace(out) == "true"
}

func decodeJSONBody(r *http.Request, dst any, allowEmpty bool) error {
	if r.Body == nil {
		if allowEmpty {
			return nil
		}
		return errors.New("request body is required")
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	if err := dec.Decode(dst); err != nil {
		if allowEmpty && errors.Is(err, io.EOF) {
			return nil
		}
		return err
	}
	return nil
}

// sanitizeGitRelPath validates that raw is a non-empty relative path inside root
// without path traversal or .git directory access (including HFS+/NTFS/case variants
// via cleanRelWorkspacePath / hasDotGitComponent). It returns the normalized
// slash-separated relative path (for git) and the resolved OS path inside root.
func sanitizeGitRelPath(root, raw string) (string, string, error) {
	cleaned, err := cleanRelWorkspacePath(raw)
	if err != nil {
		return "", "", err
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", "", errors.New("invalid workspace root")
	}
	absTarget := filepath.Join(absRoot, filepath.FromSlash(cleaned))
	rel, err := filepath.Rel(absRoot, absTarget)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", "", errors.New("path escapes workspace root")
	}
	return cleaned, absTarget, nil
}

func (s *Server) handleWorkspaceGitStage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req gitPathRequest
	if err := decodeJSONBody(r, &req, true); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	root := s.resolveRequestCWD(req.CWD)
	ctx, cancel := context.WithTimeout(r.Context(), gitOpTimeout)
	defer cancel()

	if strings.TrimSpace(req.Path) == "" {
		if _, err := runGitCmd(ctx, root, "add", "-A"); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
	} else {
		relPath, _, err := sanitizeGitRelPath(root, req.Path)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		if _, err := runGitCmd(ctx, root, "add", "--", relPath); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"status": workspaceStatus(ctx, root),
	})
}

func (s *Server) handleWorkspaceGitUnstage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req gitPathRequest
	if err := decodeJSONBody(r, &req, true); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	root := s.resolveRequestCWD(req.CWD)
	ctx, cancel := context.WithTimeout(r.Context(), gitOpTimeout)
	defer cancel()

	hasHead := hasGitHead(ctx, root)
	if strings.TrimSpace(req.Path) == "" {
		var err error
		if hasHead {
			_, err = runGitCmd(ctx, root, "reset", "HEAD")
		} else {
			_, err = runGitCmd(ctx, root, "rm", "-r", "--cached", "--ignore-unmatch", ".")
		}
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
	} else {
		relPath, _, err := sanitizeGitRelPath(root, req.Path)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		if hasHead {
			_, err = runGitCmd(ctx, root, "reset", "HEAD", "--", relPath)
		} else {
			_, err = runGitCmd(ctx, root, "rm", "--cached", "--", relPath)
		}
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"status": workspaceStatus(ctx, root),
	})
}

func (s *Server) handleWorkspaceGitCommit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req gitCommitRequest
	if err := decodeJSONBody(r, &req, false); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	msg := strings.TrimSpace(req.Message)
	if msg == "" {
		writeJSONError(w, http.StatusBadRequest, "commit message is required")
		return
	}

	root := s.resolveRequestCWD(req.CWD)
	ctx, cancel := context.WithTimeout(r.Context(), gitOpTimeout)
	defer cancel()

	if req.StageAll {
		if _, err := runGitCmd(ctx, root, "add", "-A"); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if _, err := runGitCmd(ctx, root, "commit", "-m", msg); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	hashOut, err := runGitCmd(ctx, root, "rev-parse", "--short", "HEAD")
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	firstLine := msg
	if idx := strings.IndexAny(firstLine, "\r\n"); idx >= 0 {
		firstLine = strings.TrimSpace(firstLine[:idx])
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"hash":    strings.TrimSpace(hashOut),
		"summary": firstLine,
		"status":  workspaceStatus(ctx, root),
	})
}

func (s *Server) handleWorkspaceGitDiscard(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req gitPathRequest
	if err := decodeJSONBody(r, &req, false); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	root := s.resolveRequestCWD(req.CWD)
	relPath, _, err := sanitizeGitRelPath(root, req.Path)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), gitOpTimeout)
	defer cancel()

	if _, err := runGitCmd(ctx, root, "ls-files", "--error-unmatch", "--", relPath); err == nil {
		if _, err := runGitCmd(ctx, root, "checkout", "--", relPath); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
	} else {
		absRoot, err := filepath.Abs(root)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, "invalid workspace root")
			return
		}
		if err := verifyNoDotGitAfterSymlinks(absRoot, relPath); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		wsRoot, err := os.OpenRoot(absRoot)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		defer func() { _ = wsRoot.Close() }()
		if err := wsRoot.Remove(filepath.FromSlash(relPath)); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"status": workspaceStatus(ctx, root),
	})
}

func (s *Server) handleWorkspaceGitLog(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	root := s.resolveRequestCWD(r.URL.Query().Get("cwd"))
	limit := 15
	if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
		if n, err := strconv.Atoi(rawLimit); err == nil {
			limit = n
		}
	}
	if limit < 1 {
		limit = 1
	} else if limit > 50 {
		limit = 50
	}

	ctx, cancel := context.WithTimeout(r.Context(), gitOpTimeout)
	defer cancel()

	commits := make([]gitLogCommit, 0)
	out, err := runGitCmd(ctx, root, "log", "--no-ext-diff", "--no-textconv", "-n", strconv.Itoa(limit), "--format=%h%x1f%s%x1f%an%x1f%ar")
	if err != nil {
		if !hasGitHead(ctx, root) && isGitWorkTree(ctx, root) {
			writeJSON(w, http.StatusOK, map[string]any{
				"commits": commits,
			})
			return
		}
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	lines := strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n")
	for _, line := range lines {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\x1f", 4)
		if len(parts) < 4 {
			continue
		}
		commits = append(commits, gitLogCommit{
			Hash:    parts[0],
			Subject: parts[1],
			Author:  parts[2],
			Date:    parts[3],
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"commits": commits,
	})
}
