package fleet

import (
	"bufio"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Session represents a read-only discovered session across any supported harness.
type Session struct {
	ID        string    `json:"id"`
	Harness   string    `json:"harness"` // pig, codex, dsh, codewhale, opencode
	Title     string    `json:"title"`
	CWD       string    `json:"cwd"`
	Project   string    `json:"project"`
	FilePath  string    `json:"filePath"`
	UpdatedAt time.Time `json:"updatedAt"`
	Size      int64     `json:"size"`
	Resumable bool      `json:"resumable"`
}

// SessionGroup groups discovered sessions by project working directory.
type SessionGroup struct {
	CWD      string    `json:"cwd"`
	Project  string    `json:"project"`
	Sessions []Session `json:"sessions"`
}

// DiscoverOptions controls read-only multi-harness session discovery.
type DiscoverOptions struct {
	HomeDir        string
	Limit          int
	PerSourceLimit int
}

type fileCandidate struct {
	path    string
	modTime time.Time
	size    int64
}

// DiscoverSessions scans PiG, Codex, DSH, CodeWhale, and OpenCode session stores read-only.
func DiscoverSessions(opts DiscoverOptions) []Session {
	home := opts.HomeDir
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil || home == "" {
			return nil
		}
	}
	limit := opts.Limit
	if limit <= 0 {
		limit = 80
	}
	perSource := opts.PerSourceLimit
	if perSource <= 0 {
		perSource = 40
	}

	var all []Session
	all = append(all, scanPiGSessions(filepath.Join(home, ".pig", "agent", "sessions"), perSource)...)
	all = append(all, scanCodexSessions(filepath.Join(home, ".codex"), perSource)...)
	all = append(all, scanGenericJSONLSessions(filepath.Join(home, ".dsh", "sessions"), "dsh", perSource)...)
	all = append(all, scanGenericJSONLSessions(filepath.Join(home, ".codewhale", "sessions"), "codewhale", perSource)...)
	all = append(all, scanOpenCodeSessions(filepath.Join(home, ".local", "share", "opencode", "storage", "session"), perSource)...)

	sort.Slice(all, func(i, j int) bool {
		return all[i].UpdatedAt.After(all[j].UpdatedAt)
	})
	if len(all) > limit {
		all = all[:limit]
	}
	return all
}

// GroupSessionsByProject groups sessions by normalized CWD while preserving recency order.
func GroupSessionsByProject(sessions []Session) []SessionGroup {
	byCWD := make(map[string]*SessionGroup)
	var order []string

	for _, s := range sessions {
		key := s.CWD
		if key == "" {
			key = "(unknown)"
		}
		g, ok := byCWD[key]
		if !ok {
			proj := s.Project
			if proj == "" {
				proj = projectName(s.CWD)
			}
			g = &SessionGroup{
				CWD:     s.CWD,
				Project: proj,
			}
			byCWD[key] = g
			order = append(order, key)
		}
		g.Sessions = append(g.Sessions, s)
	}

	groups := make([]SessionGroup, 0, len(order))
	for _, k := range order {
		groups = append(groups, *byCWD[k])
	}
	return groups
}

func collectRecentFiles(root string, maxDepth int, match func(name string) bool, limit int) []fileCandidate {
	if _, err := os.Stat(root); err != nil {
		return nil
	}
	var cands []fileCandidate
	rootClean := filepath.Clean(root)

	_ = filepath.WalkDir(rootClean, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != rootClean && maxDepth > 0 {
				rel, rerr := filepath.Rel(rootClean, path)
				if rerr == nil && strings.Count(rel, string(filepath.Separator))+1 > maxDepth {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if !match(d.Name()) {
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil || info.Size() == 0 {
			return nil
		}
		cands = append(cands, fileCandidate{
			path:    path,
			modTime: info.ModTime().UTC(),
			size:    info.Size(),
		})
		return nil
	})

	sort.Slice(cands, func(i, j int) bool {
		return cands[i].modTime.After(cands[j].modTime)
	})
	if len(cands) > limit {
		cands = cands[:limit]
	}
	return cands
}

func readHeadLines(path string, maxLines int, maxBytes int64) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()

	var lines []string
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 8192), int(maxBytes))
	var readBytes int64
	for scanner.Scan() {
		line := scanner.Text()
		readBytes += int64(len(line)) + 1
		lines = append(lines, line)
		if len(lines) >= maxLines || readBytes >= maxBytes {
			break
		}
	}
	return lines
}

func scanPiGSessions(root string, limit int) []Session {
	cands := collectRecentFiles(root, 3, func(name string) bool {
		return strings.HasSuffix(name, ".jsonl")
	}, limit)

	out := make([]Session, 0, len(cands))
	for _, c := range cands {
		lines := readHeadLines(c.path, 16, 16*1024)
		if len(lines) == 0 {
			continue
		}
		var header struct {
			Type      string `json:"type"`
			ID        string `json:"id"`
			Timestamp string `json:"timestamp"`
			CWD       string `json:"cwd"`
			Name      string `json:"name"`
		}
		_ = json.Unmarshal([]byte(lines[0]), &header)

		id := header.ID
		if id == "" {
			id = strings.TrimSuffix(filepath.Base(c.path), ".jsonl")
		}
		cwd := header.CWD
		title := header.Name
		updated := c.modTime

		for _, line := range lines[1:] {
			if title != "" {
				break
			}
			var entry struct {
				Type    string `json:"type"`
				Name    string `json:"name"`
				Message struct {
					Role    string `json:"role"`
					Content any    `json:"content"`
				} `json:"message"`
			}
			if json.Unmarshal([]byte(line), &entry) != nil {
				continue
			}
			if entry.Type == "session_info" && entry.Name != "" {
				title = entry.Name
				break
			}
			if entry.Type == "message" && entry.Message.Role == "user" {
				if text := extractTextContent(entry.Message.Content); text != "" {
					title = truncateTitle(text)
					break
				}
			}
		}
		if title == "" {
			title = id
		}

		out = append(out, Session{
			ID:        id,
			Harness:   "pig",
			Title:     title,
			CWD:       cwd,
			Project:   projectName(cwd),
			FilePath:  c.path,
			UpdatedAt: updated,
			Size:      c.size,
			Resumable: true,
		})
	}
	return out
}

func scanCodexSessions(codexDir string, limit int) []Session {
	indexTitles := loadCodexIndex(filepath.Join(codexDir, "session_index.jsonl"))
	cands := collectRecentFiles(filepath.Join(codexDir, "sessions"), 5, func(name string) bool {
		return strings.HasPrefix(name, "rollout-") && strings.HasSuffix(name, ".jsonl")
	}, limit)

	out := make([]Session, 0, len(cands))
	for _, c := range cands {
		lines := readHeadLines(c.path, 16, 24*1024)
		if len(lines) == 0 {
			continue
		}
		var id, cwd, title string
		for _, line := range lines {
			var env struct {
				Type    string `json:"type"`
				Payload struct {
					ID        string `json:"id"`
					SessionID string `json:"session_id"`
					CWD       string `json:"cwd"`
					Role      string `json:"role"`
					Content   any    `json:"content"`
					Message   string `json:"message"`
				} `json:"payload"`
			}
			if json.Unmarshal([]byte(line), &env) != nil {
				continue
			}
			if env.Type == "session_meta" {
				if env.Payload.ID != "" {
					id = env.Payload.ID
				} else if env.Payload.SessionID != "" {
					id = env.Payload.SessionID
				}
				if env.Payload.CWD != "" {
					cwd = env.Payload.CWD
				}
			}
			if title == "" && env.Type == "event_msg" && env.Payload.Message != "" {
				title = truncateTitle(env.Payload.Message)
			}
			if title == "" && env.Type == "response_item" && env.Payload.Role == "user" {
				if text := extractTextContent(env.Payload.Content); text != "" {
					title = truncateTitle(text)
				}
			}
		}
		if id == "" {
			id = strings.TrimSuffix(filepath.Base(c.path), ".jsonl")
		}
		if idxTitle, ok := indexTitles[id]; ok && idxTitle != "" {
			title = idxTitle
		}
		if title == "" {
			title = "Codex rollout " + shortID(id)
		}

		out = append(out, Session{
			ID:        id,
			Harness:   "codex",
			Title:     title,
			CWD:       cwd,
			Project:   projectName(cwd),
			FilePath:  c.path,
			UpdatedAt: c.modTime,
			Size:      c.size,
			Resumable: false,
		})
	}
	return out
}

func loadCodexIndex(path string) map[string]string {
	titles := make(map[string]string)
	f, err := os.Open(path)
	if err != nil {
		return titles
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 8192), 256*1024)
	for scanner.Scan() {
		var row struct {
			ID         string `json:"id"`
			ThreadName string `json:"thread_name"`
		}
		if json.Unmarshal(scanner.Bytes(), &row) == nil && row.ID != "" && row.ThreadName != "" {
			titles[row.ID] = row.ThreadName
		}
	}
	return titles
}

func scanGenericJSONLSessions(root, harness string, limit int) []Session {
	cands := collectRecentFiles(root, 4, func(name string) bool {
		return strings.HasSuffix(name, ".jsonl")
	}, limit)

	out := make([]Session, 0, len(cands))
	for _, c := range cands {
		lines := readHeadLines(c.path, 12, 16*1024)
		var id, cwd, title string
		for _, line := range lines {
			var row struct {
				ID      string `json:"id"`
				CWD     string `json:"cwd"`
				Title   string `json:"title"`
				Name    string `json:"name"`
				Goal    string `json:"goal"`
				Prompt  string `json:"prompt"`
				Role    string `json:"role"`
				Content any    `json:"content"`
			}
			if json.Unmarshal([]byte(line), &row) != nil {
				continue
			}
			if id == "" && row.ID != "" {
				id = row.ID
			}
			if cwd == "" && row.CWD != "" {
				cwd = row.CWD
			}
			if title == "" {
				switch {
				case row.Title != "":
					title = truncateTitle(row.Title)
				case row.Name != "":
					title = truncateTitle(row.Name)
				case row.Goal != "":
					title = truncateTitle(row.Goal)
				case row.Prompt != "":
					title = truncateTitle(row.Prompt)
				case row.Role == "user":
					if text := extractTextContent(row.Content); text != "" {
						title = truncateTitle(text)
					}
				}
			}
		}
		if id == "" {
			id = strings.TrimSuffix(filepath.Base(c.path), ".jsonl")
		}
		if title == "" {
			title = id
		}
		out = append(out, Session{
			ID:        id,
			Harness:   harness,
			Title:     title,
			CWD:       cwd,
			Project:   projectName(cwd),
			FilePath:  c.path,
			UpdatedAt: c.modTime,
			Size:      c.size,
			Resumable: false,
		})
	}
	return out
}

func scanOpenCodeSessions(root string, limit int) []Session {
	cands := collectRecentFiles(root, 4, func(name string) bool {
		return strings.HasSuffix(name, ".json")
	}, limit)

	out := make([]Session, 0, len(cands))
	for _, c := range cands {
		data, err := os.ReadFile(c.path)
		if err != nil || len(data) > 256*1024 {
			continue
		}
		var doc struct {
			ID        string `json:"id"`
			Title     string `json:"title"`
			Directory string `json:"directory"`
			CWD       string `json:"cwd"`
			Time      struct {
				Updated int64 `json:"updated"`
			} `json:"time"`
		}
		if json.Unmarshal(data, &doc) != nil {
			continue
		}
		id := doc.ID
		if id == "" {
			id = strings.TrimSuffix(filepath.Base(c.path), ".json")
		}
		cwd := doc.Directory
		if cwd == "" {
			cwd = doc.CWD
		}
		title := truncateTitle(doc.Title)
		if title == "" {
			title = "OpenCode " + shortID(id)
		}
		updated := c.modTime
		if doc.Time.Updated > 0 {
			if doc.Time.Updated > 1e12 {
				updated = time.UnixMilli(doc.Time.Updated).UTC()
			} else {
				updated = time.Unix(doc.Time.Updated, 0).UTC()
			}
		}
		out = append(out, Session{
			ID:        id,
			Harness:   "opencode",
			Title:     title,
			CWD:       cwd,
			Project:   projectName(cwd),
			FilePath:  c.path,
			UpdatedAt: updated,
			Size:      c.size,
			Resumable: false,
		})
	}
	return out
}

func extractTextContent(v any) string {
	switch c := v.(type) {
	case string:
		return strings.TrimSpace(c)
	case []any:
		for _, item := range c {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if text, ok := m["text"].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}
	return ""
}

func truncateTitle(s string) string {
	s = strings.TrimSpace(s)
	if idx := strings.IndexAny(s, "\r\n"); idx >= 0 {
		s = strings.TrimSpace(s[:idx])
	}
	if len(s) > 84 {
		return strings.TrimSpace(s[:81]) + "..."
	}
	return s
}

func shortID(id string) string {
	if len(id) > 10 {
		return id[:10]
	}
	return id
}

func projectName(cwd string) string {
	if cwd == "" {
		return "Workspace"
	}
	base := filepath.Base(filepath.Clean(cwd))
	if base == "" || base == "." || base == string(filepath.Separator) {
		return cwd
	}
	return base
}
