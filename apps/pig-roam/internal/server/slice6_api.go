package server

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/files"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	de "github.com/Pi-in-Go/PiG/apps/pig-roam/internal/i18n/de"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/loginimport"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/mentions"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/preferences"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/providers"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/shellenv"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	envnode "github.com/Pi-in-Go/PiG/durable/env/node"
)

const (
	maxI18nArgsJSONBytes     = 8 * 1024
	maxMentionsBodyBytes     = 256 * 1024
	maxMentionFilesCandidate = 250
	shellEnvProbeTimeout     = 1500 * time.Millisecond
)

// handleI18nDE serves GET /api/i18n/de (AudienceSignedIn).
// Supports:
//   - ?namespace=<ns>&key=<k>[&args=<json-array>][&arg=...] -> single translated entry
//   - ?namespace=<ns> -> namespace catalog summary (static entries + parameterized keys)
//   - no params -> summary of all 29 German catalogs and total entry count
func (s *Server) handleI18nDE(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	q := r.URL.Query()
	ns := strings.TrimSpace(q.Get("namespace"))
	if ns == "" {
		ns = strings.TrimSpace(q.Get("ns"))
	}
	key := strings.TrimSpace(q.Get("key"))

	if key != "" {
		if ns == "" {
			writeJSONError(w, http.StatusBadRequest, "namespace query parameter is required when key is specified")
			return
		}
		var args []any
		if rawArgs := strings.TrimSpace(q.Get("args")); rawArgs != "" {
			if len(rawArgs) > maxI18nArgsJSONBytes {
				writeJSONError(w, http.StatusBadRequest, "args parameter exceeds limit")
				return
			}
			if err := json.Unmarshal([]byte(rawArgs), &args); err != nil {
				writeJSONError(w, http.StatusBadRequest, "invalid args JSON array")
				return
			}
		} else {
			for _, a := range q["arg"] {
				args = append(args, a)
			}
		}
		val, err := de.Translate(nil, ns, key, nil, args...)
		if err != nil {
			writeJSONError(w, http.StatusNotFound, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"locale":    "de",
			"namespace": ns,
			"key":       key,
			"value":     val,
		})
		return
	}

	if ns != "" {
		cat, ok := de.CatalogByNamespace(ns)
		if !ok {
			writeJSONError(w, http.StatusNotFound, "unknown translation namespace")
			return
		}
		staticMessages := make(map[string]string)
		var paramKeys []string
		for k, v := range cat.Messages {
			if str, isStr := v.(string); isStr {
				staticMessages[k] = str
			} else {
				paramKeys = append(paramKeys, k)
			}
		}
		sort.Strings(paramKeys)
		writeJSON(w, http.StatusOK, map[string]any{
			"locale":            cat.Locale,
			"namespace":         cat.Namespace,
			"keyCount":          len(cat.Messages),
			"messages":          staticMessages,
			"parameterizedKeys": paramKeys,
		})
		return
	}

	type nsSummary struct {
		Namespace string `json:"namespace"`
		KeyCount  int    `json:"keyCount"`
	}
	summaries := make([]nsSummary, 0, len(de.Catalogs))
	totalKeys := 0
	for _, cat := range de.Catalogs {
		summaries = append(summaries, nsSummary{
			Namespace: cat.Namespace,
			KeyCount:  len(cat.Messages),
		})
		totalKeys += len(cat.Messages)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"locale":       "de",
		"catalogCount": len(de.Catalogs),
		"totalKeys":    totalKeys,
		"namespaces":   summaries,
	})
}

// handlePreferencesViews serves GET /api/preferences/views (AudienceSignedIn).
// Exposes versioned personal preferences defaults, key schema, and view metadata from internal/preferences.
func (s *Server) handlePreferencesViews(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	type viewMeta struct {
		Name    string   `json:"name"`
		Version int      `json:"version"`
		ViewID  string   `json:"viewId"`
		Default any      `json:"default"`
		Options []string `json:"options,omitempty"`
	}
	defaults := preferences.DefaultPreferencesDoc()
	languages := []string{"system"}
	for _, language := range supportedTranslationLanguages {
		languages = append(languages, language.Locale)
	}
	views := []viewMeta{
		{
			Name:    "theme",
			Version: preferences.CurrentPreferencesVersion,
			ViewID:  preferences.PluginID("view.theme"),
			Default: defaults.Theme,
			Options: []string{"system", "light", "dark"},
		},
		{
			Name:    "density",
			Version: preferences.CurrentPreferencesVersion,
			ViewID:  preferences.PluginID("view.density"),
			Default: defaults.Density,
			Options: []string{"comfortable", "compact"},
		},
		{
			Name:    "locale",
			Version: preferences.CurrentPreferencesVersion,
			ViewID:  preferences.PluginID("view.locale"),
			Default: defaults.Locale,
			Options: languages,
		},
		{
			Name:    "notifications",
			Version: preferences.CurrentPreferencesVersion,
			ViewID:  preferences.PluginID("view.notifications"),
			Default: defaults.Notifications,
		},
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"plugin":     preferences.PluginName,
		"version":    preferences.CurrentPreferencesVersion,
		"keyPattern": preferences.PreferenceKeyPattern,
		"defaults":   defaults,
		"views":      views,
	})
}

func fileContainStatus(err error) int {
	switch {
	case errors.Is(err, files.ErrPathRequired), errors.Is(err, files.ErrPathInvalid):
		return http.StatusBadRequest
	case errors.Is(err, files.ErrTargetNotFound):
		return http.StatusNotFound
	case errors.Is(err, files.ErrPathNotRelative),
		errors.Is(err, files.ErrPathEscapesRoot),
		errors.Is(err, files.ErrPathDotGitBlocked),
		errors.Is(err, files.ErrWorkspaceRoot):
		return http.StatusForbidden
	default:
		return http.StatusForbidden
	}
}

func resolveWorkspaceSubdir(rootDir, rawDir string) (resolvedRoot, targetDir, relDir string, status int, err error) {
	absRoot, err := filepath.Abs(strings.TrimSpace(rootDir))
	if err != nil {
		return "", "", "", http.StatusForbidden, files.ErrWorkspaceRoot
	}
	resolvedRoot, err = filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", "", "", http.StatusForbidden, files.ErrWorkspaceRoot
	}
	trimmed := strings.TrimSpace(rawDir)
	if trimmed == "" || trimmed == "." {
		return resolvedRoot, resolvedRoot, ".", 0, nil
	}
	rRoot, cleaned, evalTarget, err := files.ResolveContainedPath(resolvedRoot, trimmed, files.ContainOptions{
		AllowDotGit:      false,
		AllowNonExistent: false,
	})
	if err != nil {
		return "", "", "", fileContainStatus(err), err
	}
	info, statErr := os.Stat(evalTarget)
	if statErr != nil || !info.IsDir() {
		return "", "", "", http.StatusBadRequest, errors.New("dir must be a directory inside workspace")
	}
	return rRoot, evalTarget, cleaned, 0, nil
}

// handleFilesIndex serves GET /api/files/index (AudienceOwner) backed by internal/files.SearchFiles
// with strict workspace-root path containment.
func (s *Server) handleFilesIndex(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	rawCWD := strings.TrimSpace(r.URL.Query().Get("cwd"))
	rootDir := s.currentCWD()
	if rawCWD != "" {
		strictDir, ok := s.resolveStrictRequestCWD(rawCWD)
		if !ok {
			writeJSONError(w, http.StatusForbidden, "workspace is not accessible")
			return
		}
		rootDir = strictDir
	}
	rawDir := strings.TrimSpace(r.URL.Query().Get("dir"))
	if rawDir == "" {
		rawDir = strings.TrimSpace(r.URL.Query().Get("path"))
	}
	resolvedRoot, targetDir, relDir, status, err := resolveWorkspaceSubdir(rootDir, rawDir)
	if err != nil {
		s.writeError(w, status, err)
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if query == "" {
		query = strings.TrimSpace(r.URL.Query().Get("query"))
	}
	if len(query) > 200 {
		writeJSONError(w, http.StatusBadRequest, "query exceeds maximum length")
		return
	}

	e := envnode.NewNodeExecutionEnv(envnode.NodeExecutionEnvOptions{Cwd: resolvedRoot})
	host := files.MachineHost{Env: e, Home: resolvedRoot, Platform: "posix"}
	found, err := files.SearchFiles(r.Context(), host, targetDir, query)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err)
		return
	}
	safeEntries := make([]files.FilesFoundEntry, 0, len(found.Files))
	for _, entry := range found.Files {
		if _, _, _, cerr := files.ResolveContainedPath(targetDir, entry.Path); cerr != nil {
			continue
		}
		safeEntries = append(safeEntries, entry)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"cwd":     resolvedRoot,
		"dir":     relDir,
		"query":   query,
		"files":   safeEntries,
		"partial": found.Partial,
	})
}

// handleFilesComplete serves GET /api/files/complete (AudienceOwner) backed by internal/files.CompleteIn
// with strict workspace-root path containment.
func (s *Server) handleFilesComplete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	rawCWD := strings.TrimSpace(r.URL.Query().Get("cwd"))
	rootDir := s.currentCWD()
	if rawCWD != "" {
		strictDir, ok := s.resolveStrictRequestCWD(rawCWD)
		if !ok {
			writeJSONError(w, http.StatusForbidden, "workspace is not accessible")
			return
		}
		rootDir = strictDir
	}
	rawDir := strings.TrimSpace(r.URL.Query().Get("dir"))
	if rawDir == "" {
		rawDir = strings.TrimSpace(r.URL.Query().Get("path"))
	}
	resolvedRoot, targetDir, relDir, status, err := resolveWorkspaceSubdir(rootDir, rawDir)
	if err != nil {
		s.writeError(w, status, err)
		return
	}
	prefix := strings.TrimSpace(r.URL.Query().Get("prefix"))
	if prefix == "" {
		prefix = strings.TrimSpace(r.URL.Query().Get("q"))
	}
	if len(prefix) > 255 {
		writeJSONError(w, http.StatusBadRequest, "prefix exceeds maximum length")
		return
	}

	e := envnode.NewNodeExecutionEnv(envnode.NodeExecutionEnvOptions{Cwd: resolvedRoot})
	host := files.MachineHost{Env: e, Home: resolvedRoot, Platform: "posix"}
	completed, err := files.CompleteIn(r.Context(), host, targetDir, prefix)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err)
		return
	}
	safeEntries := make([]files.FilesCompletedEntry, 0, len(completed.Entries))
	for _, entry := range completed.Entries {
		if _, _, _, cerr := files.ResolveContainedPath(targetDir, entry.Name); cerr != nil {
			continue
		}
		safeEntries = append(safeEntries, entry)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"cwd":     resolvedRoot,
		"dir":     relDir,
		"prefix":  prefix,
		"entries": safeEntries,
		"partial": completed.Partial,
	})
}

func builtInFileViewers() ([]files.ViewerRegistryItem, files.FileViewer) {
	textViewer := files.FileViewer{
		Viewer: "text",
		Title:  contracts.MessageData{Namespace: files.PluginName, Key: "viewer.text"},
		Holds:  files.HoldsText,
	}
	items := []files.ViewerRegistryItem{
		{
			Plugin: files.PluginName,
			Value: files.FileViewer{
				Viewer:     "picture",
				Title:      contracts.MessageData{Namespace: files.PluginName, Key: "viewer.picture"},
				Extensions: files.MediaExtensions(files.MediaImage),
				Holds:      files.HoldsBytes,
			},
		},
		{
			Plugin: files.PluginName,
			Value: files.FileViewer{
				Viewer:     "media",
				Title:      contracts.MessageData{Namespace: files.PluginName, Key: "viewer.media"},
				Extensions: append(files.MediaExtensions(files.MediaAudio), files.MediaExtensions(files.MediaVideo)...),
				Holds:      files.HoldsBytes,
			},
		},
		{
			Plugin: files.PluginName,
			Value: files.FileViewer{
				Viewer:     "pdf",
				Title:      contracts.MessageData{Namespace: files.PluginName, Key: "viewer.pdf"},
				Extensions: []string{"pdf"},
				Holds:      files.HoldsBytes,
			},
		},
		{
			Plugin: files.PluginName,
			Value: files.FileViewer{
				Viewer:     "page",
				Title:      contracts.MessageData{Namespace: files.PluginName, Key: "viewer.page"},
				Extensions: files.PageExtensions,
				Holds:      files.HoldsText,
			},
		},
	}
	return items, textViewer
}

// handleFilesViewerPick serves GET /api/files/viewer-pick (AudienceOwner) backed by internal/files
// viewer selection & classification, rejecting traversal and symlink escapes with 400/403.
func (s *Server) handleFilesViewerPick(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	rawCWD := strings.TrimSpace(r.URL.Query().Get("cwd"))
	rootDir := s.currentCWD()
	if rawCWD != "" {
		strictDir, ok := s.resolveStrictRequestCWD(rawCWD)
		if !ok {
			writeJSONError(w, http.StatusForbidden, "workspace is not accessible")
			return
		}
		rootDir = strictDir
	}
	rawPath := r.URL.Query().Get("path")
	resolvedRoot, cleaned, _, err := files.ResolveContainedPath(rootDir, rawPath, files.ContainOptions{
		AllowDotGit:      false,
		AllowNonExistent: true,
	})
	if err != nil {
		writeJSONError(w, fileContainStatus(err), err.Error())
		return
	}
	baseName := path.Base(cleaned)
	registered, textViewer := builtInFileViewers()
	viewers := files.ViewersOf(baseName, registered, textViewer)
	classification := files.ClassifyFile(cleaned)
	writeJSON(w, http.StatusOK, map[string]any{
		"cwd":            resolvedRoot,
		"path":           cleaned,
		"classification": classification,
		"downloadMime":   files.InertDownloadMIME(baseName),
		"isPage":         files.IsPage(baseName),
		"viewers":        viewers,
	})
}

func collectContainedMentionCandidates(rootDir string, limit int) []mentions.SourceItem {
	absRoot, err := filepath.Abs(strings.TrimSpace(rootDir))
	if err != nil {
		return nil
	}
	resolvedRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return nil
	}
	var out []mentions.SourceItem
	_ = filepath.WalkDir(resolvedRoot, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if p == resolvedRoot {
			return nil
		}
		name := d.Name()
		if name == ".git" || name == "node_modules" {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, rerr := filepath.Rel(resolvedRoot, p)
		if rerr != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		if _, _, _, cerr := files.ResolveContainedPath(resolvedRoot, relSlash); cerr != nil {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		label := relSlash
		if d.IsDir() {
			label += "/"
		}
		subj := delta.JsonObjectOf("machine", "local", "path", relSlash)
		out = append(out, mentions.SourceItem{
			Key:     "file:" + relSlash,
			Label:   label,
			Hint:    string(files.FileMention.Name),
			Typed:   relSlash,
			Subject: subj,
		})
		if limit > 0 && len(out) >= limit {
			return filepath.SkipAll
		}
		return nil
	})
	return out
}

// handleMentionsComplete serves GET/POST /api/mentions/complete (guardMutation, AudienceOwner)
// backed by internal/mentions trigger extraction and ranking.
func (s *Server) handleMentionsComplete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var rawCWD, query, text string
	var cursor int
	var hasCursor bool
	limit := mentions.SourceMax

	if r.Method == http.MethodGet {
		q := r.URL.Query()
		rawCWD = strings.TrimSpace(q.Get("cwd"))
		query = strings.TrimSpace(q.Get("q"))
		if query == "" {
			query = strings.TrimSpace(q.Get("query"))
		}
		text = q.Get("text")
		if rawCur := strings.TrimSpace(q.Get("cursor")); rawCur != "" {
			n, err := strconv.Atoi(rawCur)
			if err != nil {
				writeJSONError(w, http.StatusBadRequest, "invalid cursor")
				return
			}
			cursor = n
			hasCursor = true
		}
		if rawLim := strings.TrimSpace(q.Get("limit")); rawLim != "" {
			n, err := strconv.Atoi(rawLim)
			if err != nil || n <= 0 {
				writeJSONError(w, http.StatusBadRequest, "invalid limit")
				return
			}
			if n < limit {
				limit = n
			}
		}
	} else {
		var req struct {
			CWD    string `json:"cwd"`
			Query  string `json:"query"`
			Text   string `json:"text"`
			Cursor *int   `json:"cursor"`
			Limit  int    `json:"limit"`
		}
		if status, msg := decodeLimitedJSON(r, maxMentionsBodyBytes, &req); status != 0 {
			writeJSONError(w, status, msg)
			return
		}
		rawCWD = strings.TrimSpace(req.CWD)
		query = strings.TrimSpace(req.Query)
		text = req.Text
		if req.Cursor != nil {
			cursor = *req.Cursor
			hasCursor = true
		}
		if req.Limit > 0 && req.Limit < limit {
			limit = req.Limit
		}
	}

	rootDir := s.currentCWD()
	if rawCWD != "" {
		strictDir, ok := s.resolveStrictRequestCWD(rawCWD)
		if !ok {
			writeJSONError(w, http.StatusForbidden, "workspace is not accessible")
			return
		}
		rootDir = strictDir
	}

	var trigger *mentions.TriggerMatch
	if text != "" {
		if !hasCursor {
			cursor = len(text)
		}
		if tm, ok := mentions.ExtractAtTrigger(text, cursor); ok {
			trigger = &tm
			if query == "" {
				query = tm.Query
			}
		}
	}

	candidates := collectContainedMentionCandidates(rootDir, maxMentionFilesCandidate)
	if s.cfg.Runtime != nil {
		if world := s.cfg.Runtime.ThingsWorld(); world != nil {
			if caller, _, ok := s.callerForRequest(r); ok {
				if rows, err := world.PickerList(caller, world.Pi(), "people"); err == nil {
					for _, row := range rows {
						if row.Party.Person == "" {
							continue
						}
						candidates = append(candidates, mentions.SourceItem{
							Key:     "party:person:" + row.Party.Person,
							Label:   row.Name,
							Hint:    string(mentions.PartyMention.Name),
							Subject: delta.JsonObjectOf("kind", "person", "person", row.Party.Person),
						})
					}
				}
			}
		}
	}

	ranked := mentions.ResolveAndRankCandidates(query, candidates, limit)
	writeJSON(w, http.StatusOK, map[string]any{
		"query":   query,
		"trigger": trigger,
		"items":   ranked,
		"count":   len(ranked),
	})
}

type confinedFileExpander struct {
	resolvedRoot string
}

func (c confinedFileExpander) Available(ctx context.Context, raw delta.JsonValue, at mentions.ExpandAt) (mentions.Availability, error) {
	if _, err := c.containSubject(raw); err != nil {
		return mentions.Availability{Kind: mentions.AvailabilityUnavailable}, nil
	}
	return (files.FileExpander{}).Available(ctx, raw, at)
}

func (c confinedFileExpander) Expand(ctx context.Context, raw delta.JsonValue, at mentions.ExpandAt, budget mentions.Budget) (mentions.Expanded, error) {
	rewritten, err := c.containSubject(raw)
	if err != nil {
		return mentions.Expanded{
			Kind:   mentions.ExpandedUnavailable,
			Reason: err.Error(),
		}, nil
	}
	return (files.FileExpander{}).Expand(ctx, rewritten, at, budget)
}

func (c confinedFileExpander) containSubject(raw delta.JsonValue) (delta.JsonValue, error) {
	b, err := json.Marshal(raw)
	if err != nil {
		return nil, files.ErrPathRequired
	}
	var subj files.FileSubject
	if err := json.Unmarshal(b, &subj); err != nil {
		return nil, files.ErrPathRequired
	}
	machine := strings.TrimSpace(string(subj.Machine))
	if machine == "" {
		machine = "local"
	}
	rel := strings.TrimSpace(subj.Path)
	if filepath.IsAbs(rel) {
		r, err := filepath.Rel(c.resolvedRoot, rel)
		if err != nil {
			return nil, files.ErrPathEscapesRoot
		}
		rel = filepath.ToSlash(r)
	}
	_, _, evalTarget, err := files.ResolveContainedPath(c.resolvedRoot, rel)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"machine": machine,
		"path":    evalTarget,
	}, nil
}

// handleMentionsExpand serves GET/POST /api/mentions/expand (guardMutation, AudienceOwner)
// backed by internal/mentions tokenization and expansion, with workspace containment on file mentions.
func (s *Server) handleMentionsExpand(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Text     string                   `json:"text"`
		Mentions []mentions.PlacedMention `json:"mentions"`
		CWD      string                   `json:"cwd,omitempty"`
	}
	if r.Method == http.MethodGet {
		req.Text = r.URL.Query().Get("text")
		req.CWD = r.URL.Query().Get("cwd")
	} else {
		if status, msg := decodeLimitedJSON(r, maxMentionsBodyBytes, &req); status != 0 {
			writeJSONError(w, status, msg)
			return
		}
	}

	rawCWD := strings.TrimSpace(req.CWD)
	rootDir := s.currentCWD()
	if rawCWD != "" {
		strictDir, ok := s.resolveStrictRequestCWD(rawCWD)
		if !ok {
			writeJSONError(w, http.StatusForbidden, "workspace is not accessible")
			return
		}
		rootDir = strictDir
	}
	absRoot, err := filepath.Abs(strings.TrimSpace(rootDir))
	if err != nil {
		writeJSONError(w, http.StatusForbidden, "workspace root unavailable")
		return
	}
	resolvedRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		writeJSONError(w, http.StatusForbidden, "workspace root unavailable")
		return
	}

	reg := mentions.NewMentionExpanderRegistry()
	reg.Register(mentions.PluginName, mentions.PartyMention, mentions.PartyExpander{})
	confinedFileType := mentions.DefineMentionType(string(files.FileMention.Name), contracts.Obj(
		contracts.Prop("machine", contracts.Str(contracts.Min(1))),
		contracts.Prop("path", contracts.Str(contracts.Min(1))),
	))
	reg.Register(files.PluginName, confinedFileType, confinedFileExpander{resolvedRoot: resolvedRoot})

	localEnv := envnode.NewNodeExecutionEnv(envnode.NodeExecutionEnvOptions{Cwd: resolvedRoot})
	at := &mentions.ExpandAt{
		Tools: func(_ context.Context) (*mentions.ToolsAt, error) {
			return &mentions.ToolsAt{
				Location: harness.Location{
					Machine: "local",
					Folder:  base.FolderPath(resolvedRoot),
				},
				Env: localEnv,
			}, nil
		},
	}

	svc := &mentions.ExpansionService{Expanders: reg}
	deadlineMs := base.EpochMs(time.Now().Add(5 * time.Second).UnixMilli())
	expanded, err := svc.Expand(r.Context(), req.Text, req.Mentions, deadlineMs, at)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"text":     expanded.Text,
		"mentions": expanded.Mentions,
		"tokens":   mentions.TokenizeMentions(req.Text),
	})
}

func builtInProviderTypeIDs() []providers.ProviderTypeID {
	out := make([]providers.ProviderTypeID, len(providers.BuiltInProviders))
	for i, p := range providers.BuiltInProviders {
		out[i] = providers.ProviderTypeOf(p)
	}
	return out
}

// handleLoginImportSources serves read-only GET /api/login-import/sources (AudienceOwner)
// backed by internal/loginimport. Secret values (including prefixes, lengths, or last4)
// are never exposed; only boolean presence and redacted source metadata are returned.
func (s *Server) handleLoginImportSources(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	homeDir := strings.TrimSpace(s.cfg.HomeDir)
	if homeDir == "" {
		homeDir = s.currentCWD()
	}
	candidates := loginimport.ReadLogins(
		r.Context(),
		builtInProviderTypeIDs(),
		nil,
		loginimport.SourcesConfig{HomeDir: homeDir},
	)
	deduped := loginimport.Dedupe(candidates)

	type safeSourceSummary struct {
		Row          string                    `json:"row"`
		ProviderType providers.ProviderTypeID  `json:"providerType"`
		Configured   bool                      `json:"configured"`
		Redacted     string                    `json:"redacted"`
		Sources      []loginimport.FoundSource `json:"sources"`
	}
	summaries := make([]safeSourceSummary, len(deduped.Rows))
	for i, row := range deduped.Rows {
		summaries[i] = safeSourceSummary{
			Row:          row.Row,
			ProviderType: row.ProviderType,
			Configured:   true,
			Redacted:     "***",
			Sources:      row.Sources,
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"sources":            summaries,
		"count":              len(summaries),
		"agentDirConfigured": strings.TrimSpace(os.Getenv("PI_CODING_AGENT_DIR")) != "",
		"homeSandboxed":      s.cfg.HomeDir != "",
	})
}

// handleShellEnvStatus serves read-only GET /api/shell-env/status (AudienceOwner)
// backed by internal/shellenv. Never exposes environment variable values.
func (s *Server) handleShellEnvStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	setup := shellenv.SystemShellSetup()
	homeSandboxed := false
	if strings.TrimSpace(s.cfg.HomeDir) != "" {
		setup.Home = s.cfg.HomeDir
		homeSandboxed = true
	}

	varNameSet := make(map[string]struct{})
	var orderedVars []string
	for _, pt := range builtInProviderTypeIDs() {
		for _, v := range loginimport.APIKeyVariables(string(pt)) {
			if _, seen := varNameSet[v]; !seen {
				varNameSet[v] = struct{}{}
				orderedVars = append(orderedVars, v)
			}
		}
	}
	sort.Strings(orderedVars)

	readKind := "process"
	presence := make(map[string]bool, len(orderedVars))
	for _, name := range orderedVars {
		presence[name] = strings.TrimSpace(setup.Env[name]) != ""
	}

	var tracedFiles []string
	if strings.TrimSpace(r.URL.Query().Get("probe")) == "1" {
		probeCtx, cancel := context.WithTimeout(r.Context(), shellEnvProbeTimeout)
		defer cancel()
		if sr, err := shellenv.ReadLoginShell(probeCtx, varNameSet, setup); err == nil {
			readKind = string(sr.Kind)
			for _, name := range orderedVars {
				if v := strings.TrimSpace(sr.Values[name]); v != "" {
					presence[name] = true
				}
			}
			if absHome, aerr := filepath.Abs(setup.Home); aerr == nil {
				for _, f := range sr.Files {
					if rel, rerr := filepath.Rel(absHome, f); rerr == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
						tracedFiles = append(tracedFiles, filepath.ToSlash(rel))
					}
				}
			}
		}
	}

	shellName := filepath.Base(strings.ReplaceAll(setup.Shell, `\`, "/"))
	writeJSON(w, http.StatusOK, map[string]any{
		"plugin":           shellenv.PluginName,
		"platform":         setup.Platform,
		"shell":            shellName,
		"readKind":         readKind,
		"homeSandboxed":    homeSandboxed,
		"variables":        presence,
		"watchedFiles":     tracedFiles,
		"readTimeoutMs":    int(shellenv.ReadTimeout / time.Millisecond),
		"settleDurationMs": int(shellenv.SettleDuration / time.Millisecond),
	})
}
