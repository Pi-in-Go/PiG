// SPDX-License-Identifier: MIT

package server

import (
	"context"
	"errors"
	"net/http"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/git"
)

// The reads of the Changes pane (upstream's Vcs.stack, files and patch), each of the repository holding `cwd`.

type gitReview struct {
	Kind  string     `json:"kind"`
	CWD   string     `json:"cwd"`
	Stamp string     `json:"stamp"`
	Stack *git.Stack `json:"stack,omitempty"`
}

func (s *Server) handleWorkspaceGitStack(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	s.readGit(w, r, gitStack)
}

func (s *Server) handleWorkspaceGitStamp(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	s.readGit(w, r, gitStamp)
}

func (s *Server) handleWorkspaceGitFiles(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	s.readGit(w, r, gitFiles)
}

func (s *Server) handleWorkspaceGitPatch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	s.readGit(w, r, gitPatch)
}

func (s *Server) readGit(w http.ResponseWriter, r *http.Request, read func(ctx context.Context, r *http.Request, cwd, root string) (any, error)) {
	cwd := s.resolveRequestCWD(r.URL.Query().Get("cwd"))
	root, err := git.Root(r.Context(), cwd)
	var answer any
	if err == nil {
		answer, err = read(r.Context(), r, cwd, root)
	}
	var refused *git.Error
	switch {
	case errors.As(err, &refused):
		writeJSONError(w, http.StatusBadRequest, refused.Message)
	case err != nil:
		s.writeError(w, http.StatusInternalServerError, err)
	default:
		writeJSON(w, http.StatusOK, answer)
	}
}

// gitStamp answers the stamp of the repository alone: what a page asks to learn whether its review is out of date.
func gitStamp(ctx context.Context, _ *http.Request, cwd, root string) (any, error) {
	if root == "" {
		return gitReview{Kind: "none", CWD: cwd}, nil
	}
	stamp, err := git.Stamp(ctx, root)
	return gitReview{Kind: "repository", CWD: cwd, Stamp: stamp}, err
}

func gitStack(ctx context.Context, r *http.Request, cwd, root string) (any, error) {
	// The stamp first: a change made between the two is seen at the next stamp.
	answer, err := gitStamp(ctx, r, cwd, root)
	if err != nil || root == "" {
		return answer, err
	}
	review := answer.(gitReview)
	review.Stack, err = git.StackOf(ctx, root)
	return review, err
}

var errNoRepository = &git.Error{Message: "This folder is in no repository."}

func gitRange(r *http.Request) git.Range {
	return git.Range{From: r.URL.Query().Get("from"), To: r.URL.Query().Get("to")}
}

func gitFiles(ctx context.Context, r *http.Request, _, root string) (any, error) {
	if root == "" {
		return nil, errNoRepository
	}
	return git.Files(ctx, root, gitRange(r), r.URL.Query().Get("folder"))
}

func gitPatch(ctx context.Context, r *http.Request, _, root string) (any, error) {
	if root == "" {
		return nil, errNoRepository
	}
	query := r.URL.Query()
	if query.Get("path") == "" {
		return nil, &git.Error{Message: "path is required"}
	}
	return git.Patch(ctx, root, gitRange(r), query.Get("path"), query.Get("previous"), query.Get("full") == "true")
}
