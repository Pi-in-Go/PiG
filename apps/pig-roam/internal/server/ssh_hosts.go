package server

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	maxSSHConfigBytes = 256 * 1024
	maxSSHHostsCount  = 100
	maxSSHBodyBytes   = 16 * 1024
	sshDialTimeout    = 3 * time.Second
)

// SSHConfigHost describes a single literal host entry parsed read-only from ~/.ssh/config.
// Private key paths, IdentityFile, and secret material are never read or returned.
type SSHConfigHost struct {
	Alias    string `json:"alias"`
	Hostname string `json:"hostname"`
	User     string `json:"user"`
	Port     int    `json:"port,omitempty"`
}

// SSHHostRecord is a persisted SSH host entry in PiG Roam's per-server registry.
type SSHHostRecord struct {
	ID        string `json:"id"`
	Alias     string `json:"alias,omitempty"`
	Hostname  string `json:"hostname"`
	User      string `json:"user,omitempty"`
	Port      int    `json:"port"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

var (
	sshHostIDPattern   = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,64}$`)
	sshUserPattern     = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,64}$`)
	sshDNSLabelPattern = regexp.MustCompile(`^[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)
)

func hasControlOrSpace(s string) bool {
	for i := 0; i < len(s); i++ {
		b := s[i]
		if b <= 0x20 || b == 0x7f {
			return true
		}
	}
	return false
}

func validateSSHHostname(raw string) (string, error) {
	host := strings.TrimSpace(raw)
	if host == "" {
		return "", errors.New("hostname is required")
	}
	if len(host) > 253 || hasControlOrSpace(host) || strings.HasPrefix(host, "-") {
		return "", errors.New("invalid ssh hostname")
	}
	if strings.ContainsAny(host, `/\@*?!;&|$`+"`"+`"'<>()[]{}`) {
		// Allow bracketed IPv6 only when net.ParseIP succeeds on the inner address.
		trimmed := strings.TrimPrefix(strings.TrimSuffix(host, "]"), "[")
		if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") && net.ParseIP(trimmed) != nil {
			return trimmed, nil
		}
		return "", errors.New("invalid ssh hostname")
	}
	if ip := net.ParseIP(host); ip != nil {
		return host, nil
	}
	if strings.HasSuffix(host, ".") {
		host = strings.TrimSuffix(host, ".")
	}
	labels := strings.Split(host, ".")
	if len(labels) == 0 {
		return "", errors.New("invalid ssh hostname")
	}
	for _, lbl := range labels {
		if !sshDNSLabelPattern.MatchString(lbl) {
			return "", errors.New("invalid ssh hostname")
		}
	}
	return host, nil
}

func validateSSHUser(raw string) (string, error) {
	user := strings.TrimSpace(raw)
	if user == "" {
		return "", nil
	}
	if strings.HasPrefix(user, "-") || !sshUserPattern.MatchString(user) {
		return "", errors.New("invalid ssh user")
	}
	return user, nil
}

func validateSSHAlias(raw string) (string, error) {
	alias := strings.TrimSpace(raw)
	if alias == "" {
		return "", nil
	}
	if len(alias) > 128 || hasControlOrSpace(alias) || strings.HasPrefix(alias, "-") || strings.ContainsAny(alias, "*?!/\\") {
		return "", errors.New("invalid ssh alias")
	}
	return alias, nil
}

func validateSSHPort(port int, defaultIfZero bool) (int, error) {
	if port == 0 && defaultIfZero {
		return 22, nil
	}
	if port < 1 || port > 65535 {
		return 0, errors.New("port must be between 1 and 65535")
	}
	return port, nil
}

func (s *Server) sshConfigPath() string {
	if p := strings.TrimSpace(s.cfg.SSHConfigPath); p != "" {
		return p
	}
	home := strings.TrimSpace(s.cfg.HomeDir)
	if home == "" && s.cfg.IsolatedRoot == "" {
		if h, err := os.UserHomeDir(); err == nil {
			home = h
		}
	}
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".ssh", "config")
}

func stripSSHConfigComment(line string) string {
	inSingle := false
	inDouble := false
	for i := 0; i < len(line); i++ {
		c := line[i]
		if c == '\'' && !inDouble {
			inSingle = !inSingle
		} else if c == '"' && !inSingle {
			inDouble = !inDouble
		} else if c == '#' && !inSingle && !inDouble {
			return line[:i]
		}
	}
	return line
}

func splitSSHDirective(line string) (string, string, bool) {
	trimmed := strings.TrimSpace(stripSSHConfigComment(line))
	if trimmed == "" {
		return "", "", false
	}
	for i := 0; i < len(trimmed); i++ {
		c := trimmed[i]
		if c == ' ' || c == '\t' || c == '=' {
			key := strings.ToLower(strings.TrimSpace(trimmed[:i]))
			rest := strings.TrimLeft(trimmed[i:], " \t=")
			if key == "" || rest == "" {
				return "", "", false
			}
			return key, rest, true
		}
	}
	return "", "", false
}

func unquoteSSHValue(v string) string {
	v = strings.TrimSpace(v)
	if len(v) >= 2 && ((v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'')) {
		return v[1 : len(v)-1]
	}
	return v
}

// parseSSHConfig parses ~/.ssh/config read-only, skipping wildcard/negated patterns
// and Include/IdentityFile directives, returning only {alias, hostname, user, port}.
func parseSSHConfig(raw string) []SSHConfigHost {
	text := strings.ReplaceAll(raw, "\r\n", "\n")
	hosts := make([]SSHConfigHost, 0)
	indexByAlias := make(map[string]int)
	var activeIndices []int
	inWildcardAll := false
	defaultUser := ""
	defaultPort := 0

	for _, line := range strings.Split(text, "\n") {
		key, val, ok := splitSSHDirective(line)
		if !ok {
			continue
		}
		switch key {
		case "host":
			activeIndices = nil
			inWildcardAll = false
			fields := strings.Fields(val)
			for _, pat := range fields {
				pat = unquoteSSHValue(pat)
				if pat == "*" {
					inWildcardAll = true
					continue
				}
				if pat == "" || strings.ContainsAny(pat, "*?!") || strings.HasPrefix(pat, "-") {
					continue
				}
				idx, exists := indexByAlias[pat]
				if !exists {
					idx = len(hosts)
					indexByAlias[pat] = idx
					hosts = append(hosts, SSHConfigHost{Alias: pat})
				}
				activeIndices = append(activeIndices, idx)
			}
		case "match":
			activeIndices = nil
			inWildcardAll = false
		case "hostname":
			hn := unquoteSSHValue(val)
			for _, idx := range activeIndices {
				if hosts[idx].Hostname == "" {
					hosts[idx].Hostname = hn
				}
			}
		case "user":
			u := unquoteSSHValue(val)
			if len(activeIndices) > 0 {
				for _, idx := range activeIndices {
					if hosts[idx].User == "" {
						hosts[idx].User = u
					}
				}
			} else if inWildcardAll && defaultUser == "" {
				defaultUser = u
			}
		case "port":
			p, err := strconv.Atoi(unquoteSSHValue(val))
			if err != nil || p < 1 || p > 65535 {
				continue
			}
			if len(activeIndices) > 0 {
				for _, idx := range activeIndices {
					if hosts[idx].Port == 0 {
						hosts[idx].Port = p
					}
				}
			} else if inWildcardAll && defaultPort == 0 {
				defaultPort = p
			}
		default:
			// Ignore IdentityFile, CertificateFile, Include, ProxyCommand, etc.
		}
	}

	for i := range hosts {
		if hosts[i].User == "" && defaultUser != "" {
			hosts[i].User = defaultUser
		}
		if hosts[i].Port == 0 && defaultPort != 0 {
			hosts[i].Port = defaultPort
		}
	}
	return hosts
}

func (s *Server) readSSHConfigHosts() ([]SSHConfigHost, error) {
	cfgPath := s.sshConfigPath()
	if cfgPath == "" {
		return []SSHConfigHost{}, nil
	}
	f, err := os.Open(cfgPath)
	if err != nil {
		if os.IsNotExist(err) {
			return []SSHConfigHost{}, nil
		}
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return []SSHConfigHost{}, nil
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxSSHConfigBytes))
	if err != nil {
		return nil, err
	}
	return parseSSHConfig(string(raw)), nil
}

// handleSSHConfigHosts serves read-only GET /api/ssh/config-hosts (AudienceOwner).
func (s *Server) handleSSHConfigHosts(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	hosts, err := s.readSSHConfigHosts()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "failed to read ssh config")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"hosts": hosts,
		"count": len(hosts),
	})
}

type sshHostsFile struct {
	Version int             `json:"version"`
	Hosts   []SSHHostRecord `json:"hosts"`
}

func (s *Server) loadSSHHostsLocked() (string, string, []SSHHostRecord, error) {
	dataDir, err := s.skinDataDir()
	if err != nil {
		return "", "", nil, err
	}
	fileName := "ssh-hosts.json"
	fullPath := filepath.Join(dataDir, fileName)
	raw, err := os.ReadFile(fullPath)
	if err != nil {
		if os.IsNotExist(err) {
			return dataDir, fileName, []SSHHostRecord{}, nil
		}
		return "", "", nil, err
	}
	var doc sshHostsFile
	if err := json.Unmarshal(raw, &doc); err != nil {
		return dataDir, fileName, []SSHHostRecord{}, nil
	}
	if doc.Hosts == nil {
		doc.Hosts = []SSHHostRecord{}
	}
	return dataDir, fileName, doc.Hosts, nil
}

func (s *Server) requireStrictDeleteHeaders(w http.ResponseWriter, r *http.Request) bool {
	if ct := strings.TrimSpace(r.Header.Get("Content-Type")); ct != "" || r.ContentLength > 0 {
		return s.requireStrictMutationHeaders(w, r, false)
	}
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	secFetch := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")))
	if origin != "" {
		if !sameOriginHost(origin, r.Host) {
			writeJSONError(w, http.StatusForbidden, "cross-origin mutation refused")
			return false
		}
		return true
	}
	if secFetch != "" {
		if secFetch != "same-origin" {
			writeJSONError(w, http.StatusForbidden, "cross-site mutation refused")
			return false
		}
		return true
	}
	writeJSONError(w, http.StatusForbidden, "Origin or Sec-Fetch-Site: same-origin header required")
	return false
}

func extractDeleteID(r *http.Request, prefix string, limit int64) (string, int, string) {
	id := strings.Trim(strings.TrimPrefix(r.URL.Path, prefix), "/")
	if id == "" {
		id = strings.TrimSpace(r.URL.Query().Get("id"))
	}
	if id != "" {
		return id, 0, ""
	}
	if r.Body != nil {
		body, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
		if err != nil {
			return "", http.StatusBadRequest, "failed to read request body"
		}
		if int64(len(body)) > limit {
			return "", http.StatusRequestEntityTooLarge, "request body too large"
		}
		if len(strings.TrimSpace(string(body))) > 0 {
			var req struct {
				ID string `json:"id"`
			}
			if err := json.Unmarshal(body, &req); err != nil {
				return "", http.StatusBadRequest, "invalid json request body"
			}
			id = strings.TrimSpace(req.ID)
		}
	}
	return id, 0, ""
}

// handleSSHHosts serves GET/POST/DELETE /api/ssh/hosts (AudienceOwner).
func (s *Server) handleSSHHosts(w http.ResponseWriter, r *http.Request) {
	b := s.ensureBatchState()
	b.sshMu.Lock()
	defer b.sshMu.Unlock()

	switch r.Method {
	case http.MethodGet:
		_, _, hosts, err := s.loadSSHHostsLocked()
		if err != nil {
			writeJSONError(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"hosts": hosts,
			"count": len(hosts),
		})
	case http.MethodPost:
		if !s.requireStrictMutationHeaders(w, r, false) {
			return
		}
		var req struct {
			ID       string `json:"id"`
			Alias    string `json:"alias"`
			Hostname string `json:"hostname"`
			Host     string `json:"host"`
			User     string `json:"user"`
			Port     int    `json:"port"`
		}
		if status, msg := decodeLimitedJSON(r, maxSSHBodyBytes, &req); status != 0 {
			writeJSONError(w, status, msg)
			return
		}
		rawHostname := req.Hostname
		if strings.TrimSpace(rawHostname) == "" {
			rawHostname = req.Host
		}
		hostname, err := validateSSHHostname(rawHostname)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		alias, err := validateSSHAlias(req.Alias)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		if alias == "" {
			alias = hostname
		}
		user, err := validateSSHUser(req.User)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		port, err := validateSSHPort(req.Port, true)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		id := strings.TrimSpace(req.ID)
		if id != "" && !sshHostIDPattern.MatchString(id) {
			writeJSONError(w, http.StatusBadRequest, "invalid ssh host id")
			return
		}

		dataDir, fileName, hosts, err := s.loadSSHHostsLocked()
		if err != nil {
			writeJSONError(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		now := time.Now().UTC().Format(time.RFC3339)
		if id == "" {
			id = randomHexID("ssh_")
		}
		updatedIdx := -1
		for i, h := range hosts {
			if h.ID == id {
				updatedIdx = i
				break
			}
		}
		if updatedIdx < 0 && len(hosts) >= maxSSHHostsCount {
			writeJSONError(w, http.StatusBadRequest, "maximum ssh host limit reached")
			return
		}
		var rec SSHHostRecord
		statusCode := http.StatusCreated
		if updatedIdx >= 0 {
			rec = hosts[updatedIdx]
			rec.Alias = alias
			rec.Hostname = hostname
			rec.User = user
			rec.Port = port
			rec.UpdatedAt = now
			hosts[updatedIdx] = rec
			statusCode = http.StatusOK
		} else {
			rec = SSHHostRecord{
				ID:        id,
				Alias:     alias,
				Hostname:  hostname,
				User:      user,
				Port:      port,
				CreatedAt: now,
				UpdatedAt: now,
			}
			hosts = append(hosts, rec)
		}
		if err := writeJSONViaTempAtomic(dataDir, fileName, sshHostsFile{Version: 1, Hosts: hosts}); err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, statusCode, map[string]any{
			"host":  rec,
			"hosts": hosts,
			"count": len(hosts),
		})
	case http.MethodDelete:
		if !s.requireStrictDeleteHeaders(w, r) {
			return
		}
		id, status, msg := extractDeleteID(r, "/api/ssh/hosts", maxSSHBodyBytes)
		if status != 0 {
			writeJSONError(w, status, msg)
			return
		}
		if id == "" || !sshHostIDPattern.MatchString(id) {
			writeJSONError(w, http.StatusBadRequest, "valid ssh host id is required")
			return
		}
		dataDir, fileName, hosts, err := s.loadSSHHostsLocked()
		if err != nil {
			writeJSONError(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		next := make([]SSHHostRecord, 0, len(hosts))
		found := false
		for _, h := range hosts {
			if h.ID == id {
				found = true
				continue
			}
			next = append(next, h)
		}
		if !found {
			writeJSONError(w, http.StatusNotFound, "ssh host not found")
			return
		}
		if err := writeJSONViaTempAtomic(dataDir, fileName, sshHostsFile{Version: 1, Hosts: next}); err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"deleted": id,
			"hosts":   next,
			"count":   len(next),
		})
	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// handleSSHTest serves POST /api/ssh/test (AudienceOwner) using a bounded 3s pure-Go TCP dial.
// It never invokes ssh or any shell subprocess.
func (s *Server) handleSSHTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !s.requireStrictMutationHeaders(w, r, false) {
		return
	}
	var req struct {
		ID       string `json:"id"`
		Hostname string `json:"hostname"`
		Host     string `json:"host"`
		Port     int    `json:"port"`
	}
	if status, msg := decodeLimitedJSON(r, maxSSHBodyBytes, &req); status != 0 {
		writeJSONError(w, status, msg)
		return
	}

	rawHostname := strings.TrimSpace(req.Hostname)
	if rawHostname == "" {
		rawHostname = strings.TrimSpace(req.Host)
	}
	port := req.Port
	if rawHostname == "" && strings.TrimSpace(req.ID) != "" {
		id := strings.TrimSpace(req.ID)
		if !sshHostIDPattern.MatchString(id) {
			writeJSONError(w, http.StatusBadRequest, "invalid ssh host id")
			return
		}
		b := s.ensureBatchState()
		b.sshMu.Lock()
		_, _, hosts, err := s.loadSSHHostsLocked()
		b.sshMu.Unlock()
		if err != nil {
			writeJSONError(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		for _, h := range hosts {
			if h.ID == id {
				rawHostname = h.Hostname
				if port == 0 {
					port = h.Port
				}
				break
			}
		}
		if rawHostname == "" {
			writeJSONError(w, http.StatusNotFound, "ssh host not found")
			return
		}
	}

	hostname, err := validateSSHHostname(rawHostname)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	validPort, err := validateSSHPort(port, true)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	addr := net.JoinHostPort(hostname, strconv.Itoa(validPort))
	start := time.Now()
	conn, dialErr := net.DialTimeout("tcp", addr, sshDialTimeout)
	latencyMs := time.Since(start).Milliseconds()
	if conn != nil {
		_ = conn.Close()
	}

	resp := map[string]any{
		"reachable": dialErr == nil,
		"host":      hostname,
		"port":      validPort,
		"latencyMs": latencyMs,
	}
	if dialErr != nil {
		resp["error"] = dialErr.Error()
	}
	writeJSON(w, http.StatusOK, resp)
}
