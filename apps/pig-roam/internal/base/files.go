package base

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Default Pi constants (apps/p4/src/files.ts:19-22).
const (
	DefaultPi   = "default"
	DefaultPort = 8799
)

// PiChoice identifies which Pi a CLI invocation targets (--pi <name>, --dir <path>, or default).
type PiChoice struct {
	Pi  string
	Dir string
}

// PiEntry is one discovered named Pi under the Pis root.
type PiEntry struct {
	Name    string
	DataDir string
}

// PiConfig is the persisted <dataDir>/pi.json file (apps/p4/src/files.ts:66).
type PiConfig struct {
	PluginsOff             map[string]bool `json:"-"`
	Port                   *int            `json:"port,omitempty"`
	Host                   string          `json:"host,omitempty"`
	AllowRemote            *bool           `json:"allowRemote,omitempty"`
	AllowRemoteTerminal    *bool           `json:"allowRemoteTerminal,omitempty"`
	AllowUserCLIExtensions *bool           `json:"allowUserCliExtensions,omitempty"`
	Lane                   string          `json:"lane,omitempty"`
	Transport              json.RawMessage `json:"transport,omitempty"`
}

var piNameRegex = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// IsPiName reports whether name is a valid Pi instance name (apps/p4/src/files.ts:25).
func IsPiName(name string) bool {
	return piNameRegex.MatchString(name)
}

// PisRoot returns $PIG_ROAM_HOME or ~/.pig-roam.
func PisRoot() (string, error) {
	if env := strings.TrimSpace(os.Getenv("PIG_ROAM_HOME")); env != "" {
		return filepath.Abs(env)
	}
	home, err := userHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".pig-roam"), nil
}

func userHomeDir() (string, error) {
	if h := os.Getenv("HOME"); h != "" {
		return h, nil
	}
	return os.UserHomeDir()
}

// DataDirOf resolves the data directory for choice (apps/p4/src/files.ts:30).
func DataDirOf(choice PiChoice) (string, error) {
	if choice.Dir != "" {
		return filepath.Abs(choice.Dir)
	}
	root, err := PisRoot()
	if err != nil {
		return "", err
	}
	name := choice.Pi
	if name == "" {
		name = DefaultPi
	}
	return filepath.Join(root, name), nil
}

func isReservedRootDir(name string) bool {
	switch name {
	case "prompts", "skills", "uploads", "imports", "plugins", "extensions", "node_modules":
		return true
	default:
		return false
	}
}

// Pis lists every valid named Pi directory under PisRoot ($PIG_ROAM_HOME or ~/.pig-roam),
// sorted by name (apps/p4/src/files.ts:35). Shared machine resource directories
// (prompts, skills, uploads, imports, plugins, extensions, node_modules) are ignored.
func Pis() ([]PiEntry, error) {
	root, err := PisRoot()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var out []PiEntry
	for _, entry := range entries {
		if entry.IsDir() && IsPiName(entry.Name()) && !isReservedRootDir(entry.Name()) {
			out = append(out, PiEntry{
				Name:    entry.Name(),
				DataDir: filepath.Join(root, entry.Name()),
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// PickedPort returns the port the Pi with dataDir picked at its first start
// without a declared port (<dataDir>/port.json), or (nil, nil) if absent.
func PickedPort(dataDir string) (*int, error) {
	path := pickedPortFile(dataDir)
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	return parseStoredPort(path, m["port"])
}

func parseStoredPort(path string, raw json.RawMessage) (*int, error) {
	var f float64
	if err := json.Unmarshal(raw, &f); err != nil || f < 1 || f > 65535 || math.Trunc(f) != f {
		return nil, fmt.Errorf("%s: \"port\" must be a port number", path)
	}
	p := int(f)
	return &p, nil
}

// KeepPickedPort persists a machine-selected port to <dataDir>/port.json with
// 0600 permissions, leaving <dataDir>/pi.json untouched.
func KeepPickedPort(dataDir string, port int) error {
	path := pickedPortFile(dataDir)
	if port < 1 || port > 65535 {
		return fmt.Errorf("%s: \"port\" must be a port number", path)
	}
	b, err := json.MarshalIndent(struct {
		Port int `json:"port"`
	}{Port: port}, "", "\t")
	if err != nil {
		return err
	}
	return WritePrivate(path, string(b))
}

// UndeclaredPort returns the port a Pi with dataDir listens on when nothing
// declares one: its picked port from <dataDir>/port.json, else DefaultPort (8799)
// for the default Pi and 0 (ephemeral, then kept) for others. Compares real paths
// so a symlinked HOME still matches the default Pi.
func UndeclaredPort(dataDir string) (port int, picked bool, err error) {
	p, err := PickedPort(dataDir)
	if err != nil {
		return 0, false, err
	}
	if p != nil {
		return *p, true, nil
	}
	defaultRaw, err := DataDirOf(PiChoice{})
	if err != nil {
		return 0, false, err
	}
	if realPathOrBestEffort(dataDir) == realPathOrBestEffort(defaultRaw) {
		return DefaultPort, false, nil
	}
	return 0, false, nil
}

func realPathOrBestEffort(p string) string {
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		return resolved
	}
	return filepath.Clean(p)
}

// ReadConfig reads and validates <dataDir>/pi.json, returning nil if missing.
func ReadConfig(dataDir string) (*PiConfig, error) {
	path := configFile(dataDir)
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	cfg := &PiConfig{}
	if plugins := m["plugins"]; plugins != nil {
		// Pi Roam src/plugin-switches.ts: an entry in both lists says nothing.
		// Invalid entries don't turn off other plugins or invalidate unrelated settings.
		var lists struct{ Off, On []any }
		if json.Unmarshal(plugins, &lists) == nil && len(lists.Off) > 0 {
			cfg.PluginsOff = make(map[string]bool, len(lists.Off))
			for _, item := range lists.Off {
				if name, ok := item.(string); ok && name != "" {
					cfg.PluginsOff[name] = true
				}
			}
			for _, item := range lists.On {
				if name, ok := item.(string); ok {
					delete(cfg.PluginsOff, name)
				}
			}
			for _, name := range []string{"backup", "sign-in", "chrome", "things", "host-bridge", "control", "runner"} {
				delete(cfg.PluginsOff, "pi."+name)
				delete(cfg.PluginsOff, "@pig-roam/"+name)
			}
		}
	}
	if rawPort, hasPort := m["port"]; hasPort {
		cfg.Port, err = parseStoredPort(path, rawPort)
		if err != nil {
			return nil, err
		}
	}
	if rawHost, hasHost := m["host"]; hasHost && string(rawHost) != "null" {
		var h string
		if err := json.Unmarshal(rawHost, &h); err != nil {
			return nil, fmt.Errorf("%s: \"host\" must be a string", path)
		}
		cfg.Host = strings.TrimSpace(h)
	}
	if rawAR, hasAR := m["allowRemote"]; hasAR && string(rawAR) != "null" {
		var b bool
		if err := json.Unmarshal(rawAR, &b); err != nil {
			return nil, fmt.Errorf("%s: \"allowRemote\" must be a boolean", path)
		}
		cfg.AllowRemote = &b
	}
	if rawART, hasART := m["allowRemoteTerminal"]; hasART && string(rawART) != "null" {
		var b bool
		if err := json.Unmarshal(rawART, &b); err != nil {
			return nil, fmt.Errorf("%s: \"allowRemoteTerminal\" must be a boolean", path)
		}
		cfg.AllowRemoteTerminal = &b
	}
	if rawExt, hasExt := m["allowUserCliExtensions"]; hasExt && string(rawExt) != "null" {
		var b bool
		if err := json.Unmarshal(rawExt, &b); err != nil {
			return nil, fmt.Errorf("%s: \"allowUserCliExtensions\" must be a boolean", path)
		}
		cfg.AllowUserCLIExtensions = &b
	}
	if rawLane, hasLane := m["lane"]; hasLane && string(rawLane) != "null" {
		var l string
		if err := json.Unmarshal(rawLane, &l); err != nil {
			return nil, fmt.Errorf("%s: \"lane\" must be a string", path)
		}
		cfg.Lane = strings.TrimSpace(l)
	}
	if rawTr, hasTr := m["transport"]; hasTr && string(rawTr) != "null" {
		var obj map[string]any
		if err := json.Unmarshal(rawTr, &obj); err != nil {
			return nil, fmt.Errorf("%s: \"transport\" must be a JSON object", path)
		}
		cfg.Transport = append(json.RawMessage(nil), rawTr...)
	}
	return cfg, nil
}

func configFile(dataDir string) string {
	return filepath.Join(dataDir, "pi.json")
}

func pickedPortFile(dataDir string) string {
	return filepath.Join(dataDir, "port.json")
}

// OpenDataDir creates path (mode 0700), resolves its real path, validates ownership/parent/socket
// path length, and enforces 0700 permissions (apps/p4/src/files.ts:92).
func OpenDataDir(path string) (string, error) {
	if err := os.MkdirAll(path, 0o700); err != nil {
		return "", err
	}
	dataDir, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	if _, err := checkDataDir(dataDir); err != nil {
		return "", err
	}
	if err := chmodPrivateDir(dataDir); err != nil {
		return "", err
	}
	return dataDir, nil
}

// ExistingDataDir validates an existing data directory before asking its sockets.
// Returns ("", nil) if the directory does not exist (apps/p4/src/files.ts:105).
func ExistingDataDir(path string) (string, error) {
	dataDir, err := filepath.EvalSymlinks(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	mode, err := checkDataDir(dataDir)
	if err != nil {
		return "", err
	}
	if err := checkPrivateMode(dataDir, mode); err != nil {
		return "", err
	}
	return dataDir, nil
}

// PrivateDirectory creates dir (and parents) with mode 0700 and tightens mode to 0700
// (apps/p4/src/files.ts:151).
func PrivateDirectory(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return chmodPrivateDir(dir)
}

// EnsurePrivateStore ensures path exists with mode 0600 and tightens path, path-wal, path-shm
// to 0600 (apps/p4/src/files.ts:160).
func EnsurePrivateStore(path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	for _, candidate := range []string{path, path + "-wal", path + "-shm"} {
		if err := chmodPrivateFile(candidate); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// WritePrivate atomically writes text to path with mode 0600: creates a random temp file
// in the same directory, fsyncs it, renames over path, and flushes the parent directory
// (apps/p4/src/files.ts:174).
func WritePrivate(path, text string) error {
	dir := filepath.Dir(path)
	var rnd [9]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return err
	}
	tmp := filepath.Join(dir, "."+base64.RawURLEncoding.EncodeToString(rnd[:])+".tmp")
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	writeErr := func() error {
		defer f.Close()
		if _, err := f.WriteString(text); err != nil {
			return err
		}
		return f.Sync()
	}()
	if writeErr != nil {
		_ = os.Remove(tmp)
		return writeErr
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return syncDir(dir)
}
