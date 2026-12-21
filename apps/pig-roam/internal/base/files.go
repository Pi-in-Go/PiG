package base

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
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
	Port *int `json:"port,omitempty"`
}

var piNameRegex = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// IsPiName reports whether name is a valid Pi instance name (apps/p4/src/files.ts:25).
func IsPiName(name string) bool {
	return piNameRegex.MatchString(name)
}

// PisRoot returns $PIG_ROAM_HOME (falling back to legacy $PIGGY_HOME) or ~/.pig-roam.
func PisRoot() (string, error) {
	if env := strings.TrimSpace(os.Getenv("PIG_ROAM_HOME")); env != "" {
		return filepath.Abs(env)
	}
	if env := strings.TrimSpace(os.Getenv("PIGGY_HOME")); env != "" {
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

// Pis lists every valid named Pi directory under PisRoot ($PIG_ROAM_HOME, legacy $PIGGY_HOME, or ~/.pig-roam),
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

// KeptPort returns the port kept in pi.json, or DefaultPort (8799) for the default Pi
// and 0 (ephemeral) for other Pis. Compares real paths so symlinked HOME still matches
// the default Pi (apps/p4/src/files.ts:48).
func KeptPort(dataDir string) (port int, kept bool, err error) {
	cfg, err := ReadConfig(dataDir)
	if err != nil {
		return 0, false, err
	}
	if cfg != nil && cfg.Port != nil {
		return *cfg.Port, true, nil
	}
	defaultRaw, err := DataDirOf(PiChoice{})
	if err != nil {
		return 0, false, err
	}
	defaultDir, err := filepath.EvalSymlinks(defaultRaw)
	if err != nil {
		defaultDir = defaultRaw
	}
	if dataDir == defaultDir {
		return DefaultPort, false, nil
	}
	return 0, false, nil
}

// KeepPort persists port to <dataDir>/pi.json with 0600 permissions (apps/p4/src/files.ts:56).
func KeepPort(dataDir string, port int) error {
	b, err := json.MarshalIndent(struct {
		Port int `json:"port"`
	}{Port: port}, "", "\t")
	if err != nil {
		return err
	}
	return WritePrivate(configFile(dataDir), string(b))
}

// KeepConfig creates an empty <dataDir>/pi.json if none exists yet (apps/p4/src/files.ts:61).
func KeepConfig(dataDir string) error {
	cfg, err := ReadConfig(dataDir)
	if err != nil {
		return err
	}
	if cfg == nil {
		return WritePrivate(configFile(dataDir), "{}")
	}
	return nil
}

// ReadConfig reads and validates <dataDir>/pi.json, returning nil if missing (apps/p4/src/files.ts:66).
func ReadConfig(dataDir string) (*PiConfig, error) {
	path := configFile(dataDir)
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	rawPort, hasPort := m["port"]
	if !hasPort {
		return &PiConfig{}, nil
	}
	f, ok := rawPort.(float64)
	if !ok || f != float64(int(f)) || f <= 0 || f > 65535 {
		return nil, fmt.Errorf("%s: \"port\" must be a port number", path)
	}
	p := int(f)
	return &PiConfig{Port: &p}, nil
}

func configFile(dataDir string) string {
	return filepath.Join(dataDir, "pi.json")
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
