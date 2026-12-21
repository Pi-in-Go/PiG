package shellenv

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

const (
	// ReadTimeout is the maximum time a login shell invocation may run.
	ReadTimeout = 5 * time.Second
	// MaxOutputBytes caps stdout and stderr individually from a login shell run.
	MaxOutputBytes = 16 * 1024 * 1024
)

// ShellOutput holds the exit code (nil when killed/signaled) and output buffers.
// Upstream: apps/p4/plugins/shell-env/login-shell-env.ts:17.
type ShellOutput struct {
	Code   *int
	Stdout []byte
	Stderr []byte
}

// RunShell executes file with args in cwd with env, stdin closed, and bounded timeout/output.
// Upstream: apps/p4/plugins/shell-env/login-shell-env.ts:23-27.
type RunShell func(ctx context.Context, file string, args []string, env map[string]string, cwd string) (ShellOutput, error)

// ShellSetup describes the target machine's shell, home, environment, and runner.
// Upstream: apps/p4/plugins/shell-env/login-shell-env.ts:30-36.
type ShellSetup struct {
	Platform string
	Shell    string
	Home     string
	Env      map[string]string
	Run      RunShell
}

// ShellReadKind discriminates a ShellRead result.
type ShellReadKind string

const (
	ShellReadShell    ShellReadKind = "shell"
	ShellReadRegistry ShellReadKind = "registry"
	ShellReadSkipped  ShellReadKind = "skipped"
)

// ShellRead holds the result of reading the login shell or Windows registry.
// Upstream: apps/p4/plugins/shell-env/login-shell-env.ts:43-51.
type ShellRead struct {
	Kind    ShellReadKind
	Values  map[string]string
	Files   []string
	Folders []string
	Shell   string
}

// RegistryValue is one Windows registry environment value and its type.
// Upstream: apps/p4/plugins/shell-env/login-shell-env.ts:250.
type RegistryValue struct {
	Name  string
	Type  string
	Value string
}

type shellKind string

const (
	kindZsh   shellKind = "zsh"
	kindBash  shellKind = "bash"
	kindFish  shellKind = "fish"
	kindNu    shellKind = "nu"
	kindOther shellKind = "other"
)

type traceSpec struct {
	args []string
	ps4  string
	has  bool
}

var traceSpecs = map[shellKind]traceSpec{
	kindZsh:   {args: []string{"-o", "SOURCE_TRACE"}, ps4: "+%N:%i> ", has: true},
	kindBash:  {args: []string{"-x"}, ps4: "+${BASH_SOURCE}:${LINENO}> ", has: true},
	kindFish:  {},
	kindOther: {},
}

var registryKeys = []string{
	`HKCU\Environment`,
	`HKLM\SYSTEM\CurrentControlSet\Control\Session Manager\Environment`,
}

var (
	zshTraceRe  = regexp.MustCompile(`^\+(.+):\d+> <sourcetrace>$`)
	bashTraceRe = regexp.MustCompile(`^\++([^\n]*?):\d+> `)
	regLineRe   = regexp.MustCompile(`^ {4}(.+?) {4}(REG_[A-Z_]+)(?: {4}(.*))?$`)
	regVarRe    = regexp.MustCompile(`%([^%]+)%`)
)

// ShellValues returns the values of names set in the login shell setup describes
// (empty map for a skipped shell).
// Upstream: apps/p4/plugins/shell-env/login-shell-env.ts:54-57.
func ShellValues(ctx context.Context, names map[string]struct{}, setup ShellSetup) (map[string]string, error) {
	read, err := ReadLoginShell(ctx, names, setup)
	if err != nil {
		return nil, err
	}
	if read.Kind == ShellReadSkipped || read.Values == nil {
		return map[string]string{}, nil
	}
	return read.Values, nil
}

// ReadLoginShell reads names from the login shell setup describes (or Windows
// registry on Windows platforms), along with traced/known startup files and folders.
// Upstream: apps/p4/plugins/shell-env/login-shell-env.ts:60-75.
func ReadLoginShell(ctx context.Context, names map[string]struct{}, setup ShellSetup) (ShellRead, error) {
	if isWindowsPlatform(setup.Platform) {
		vals, err := readRegistry(ctx, names, setup)
		if err != nil {
			return ShellRead{}, err
		}
		return ShellRead{Kind: ShellReadRegistry, Values: vals}, nil
	}
	if containsNullByte(setup.Shell) || containsNullByte(setup.Home) {
		return ShellRead{}, errors.New("shell-env: the login shell could not be read")
	}
	kind := detectShellKind(setup.Shell)
	if kind == kindNu {
		return ShellRead{Kind: ShellReadSkipped, Shell: shellBaseName(setup.Shell)}, nil
	}
	marker := "__pi_env_" + uuid.NewString() + "__"
	command := fmt.Sprintf("printf '%%s' '%s'; env -0", marker)

	out, ok := shellOutput(ctx, setup, kind, []string{"-l", "-i", "-c", command}, marker)
	if !ok {
		out, ok = shellOutput(ctx, setup, kind, []string{"-l", "-c", command}, marker)
	}
	if !ok {
		return ShellRead{}, errors.New("shell-env: the login shell could not be read")
	}

	values := EnvValues(out.Stdout, marker, names)
	var traced []string
	switch kind {
	case kindZsh:
		traced = ZshSourced(string(out.Stderr))
	case kindBash:
		traced = BashSourced(string(out.Stderr), setup.Home)
	}
	knownFiles, knownFolders := knownStartupPaths(kind, setup)
	files := dedupeStrings(append(traced, knownFiles...))
	return ShellRead{
		Kind:    ShellReadShell,
		Values:  values,
		Files:   files,
		Folders: knownFolders,
	}, nil
}

// SystemShellSetup returns a ShellSetup for the current OS machine.
// Upstream: apps/p4/plugins/shell-env/login-shell-env.ts:78-86.
func SystemShellSetup() ShellSetup {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = accountShell()
	}
	if shell == "" {
		shell = "/bin/sh"
	}
	home, _ := os.UserHomeDir()
	env := make(map[string]string)
	for _, kv := range os.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok {
			env[k] = v
		}
	}
	return ShellSetup{
		Platform: runtime.GOOS,
		Shell:    shell,
		Home:     home,
		Env:      env,
		Run:      RunShellOS,
	}
}

func isWindowsPlatform(platform string) bool {
	return platform == "windows" || platform == "win32"
}

func shellBaseName(shell string) string {
	// Support both POSIX and Windows-style paths in cross-platform tests.
	s := strings.ReplaceAll(shell, `\`, "/")
	return path.Base(s)
}

func detectShellKind(shell string) shellKind {
	switch shellBaseName(shell) {
	case "zsh":
		return kindZsh
	case "bash":
		return kindBash
	case "fish":
		return kindFish
	case "nu", "nushell":
		return kindNu
	default:
		return kindOther
	}
}

func shellOutput(ctx context.Context, setup ShellSetup, kind shellKind, args []string, marker string) (ShellOutput, bool) {
	if setup.Run == nil || setup.Shell == "" {
		return ShellOutput{}, false
	}
	spec := traceSpecs[kind]
	fullArgs := make([]string, 0, len(spec.args)+len(args))
	fullArgs = append(fullArgs, spec.args...)
	fullArgs = append(fullArgs, args...)
	for _, a := range fullArgs {
		if containsNullByte(a) {
			return ShellOutput{}, false
		}
	}
	env := copyEnvSanitized(setup.Env)
	if spec.has {
		env["PS4"] = spec.ps4
	}
	out, err := setup.Run(ctx, setup.Shell, fullArgs, env, setup.Home)
	if err != nil {
		return ShellOutput{}, false
	}
	if !bytes.Contains(out.Stdout, []byte(marker)) {
		return ShellOutput{}, false
	}
	return out, true
}

// EnvValues parses `env -0` output after marker, keeping only variables in names.
// Upstream: apps/p4/plugins/shell-env/login-shell-env.ts:141-155.
func EnvValues(stdout []byte, marker string, names map[string]struct{}) map[string]string {
	values := make(map[string]string)
	idx := bytes.Index(stdout, []byte(marker))
	if idx < 0 {
		return values
	}
	rest := string(stdout[idx+len(marker):])
	for _, entry := range strings.Split(rest, "\x00") {
		at := strings.IndexByte(entry, '=')
		if at <= 0 {
			continue
		}
		name := entry[:at]
		if _, wanted := names[name]; wanted {
			values[name] = entry[at+1:]
		}
	}
	return values
}

// ZshSourced parses zsh SOURCE_TRACE lines from stderr, preserving order and
// keeping only unique absolute paths.
// Upstream: apps/p4/plugins/shell-env/login-shell-env.ts:158-165.
func ZshSourced(stderr string) []string {
	var files []string
	for _, line := range strings.Split(stderr, "\n") {
		line = strings.TrimSuffix(line, "\r")
		m := zshTraceRe.FindStringSubmatch(line)
		if len(m) >= 2 && strings.HasPrefix(m[1], "/") {
			files = append(files, m[1])
		}
	}
	return dedupeStrings(files)
}

// BashSourced parses bash -x PS4 lines from stderr, resolving relative paths
// against home and preserving order without reading traced command payloads.
// Upstream: apps/p4/plugins/shell-env/login-shell-env.ts:172-181.
func BashSourced(stderr, home string) []string {
	var files []string
	for _, line := range strings.Split(stderr, "\n") {
		m := bashTraceRe.FindStringSubmatch(line)
		if len(m) < 2 || m[1] == "" {
			continue
		}
		file := m[1]
		if !strings.HasPrefix(file, "/") {
			file = path.Join(home, file)
		}
		files = append(files, file)
	}
	return dedupeStrings(files)
}

func knownStartupPaths(kind shellKind, setup ShellSetup) (files []string, folders []string) {
	config := setup.Env["XDG_CONFIG_HOME"]
	if config == "" {
		config = path.Join(setup.Home, ".config")
	}
	if setup.Platform == "linux" {
		files = append(files, "/etc/environment")
		folders = append(folders, path.Join(config, "environment.d"))
	}
	switch kind {
	case kindZsh:
		zdot := setup.Env["ZDOTDIR"]
		if zdot == "" {
			zdot = setup.Home
		}
		for _, name := range []string{".zshenv", ".zprofile", ".zshrc", ".zlogin"} {
			files = append(files, path.Join(zdot, name))
		}
		for _, name := range []string{"zshenv", "zprofile", "zshrc", "zlogin"} {
			files = append(files, path.Join("/etc", name))
		}
	case kindBash:
		for _, name := range []string{".bash_profile", ".bash_login", ".profile", ".bashrc"} {
			files = append(files, path.Join(setup.Home, name))
		}
		files = append(files, "/etc/profile", "/etc/bashrc")
	case kindFish:
		files = append(files,
			path.Join(config, "fish", "config.fish"),
			path.Join(config, "fish", "fish_variables"),
			"/etc/fish/config.fish",
		)
		folders = append(folders, path.Join(config, "fish", "conf.d"), "/etc/fish/conf.d")
	case kindOther:
		files = append(files, path.Join(setup.Home, ".profile"), "/etc/profile")
	}
	return files, folders
}

func readRegistry(ctx context.Context, names map[string]struct{}, setup ShellSetup) (map[string]string, error) {
	if setup.Run == nil {
		return map[string]string{}, nil
	}
	results := make([]map[string]RegistryValue, len(registryKeys))
	var wg sync.WaitGroup
	for i, key := range registryKeys {
		wg.Add(1)
		go func(idx int, regKey string) {
			defer wg.Done()
			out, err := setup.Run(ctx, "reg", []string{"query", regKey}, copyEnvSanitized(setup.Env), setup.Home)
			if err != nil {
				results[idx] = map[string]RegistryValue{}
				return
			}
			results[idx] = ParseRegistry(string(out.Stdout))
		}(i, key)
	}
	wg.Wait()
	return RegistryValues(names, results[0], results[1], setup.Env), nil
}

// ParseRegistry parses `reg query` output (`    <name>    <type>    <value>`)
// keyed by upper-cased variable name.
// Upstream: apps/p4/plugins/shell-env/login-shell-env.ts:253-261.
func ParseRegistry(stdout string) map[string]RegistryValue {
	values := make(map[string]RegistryValue)
	norm := strings.ReplaceAll(stdout, "\r\n", "\n")
	for _, line := range strings.Split(norm, "\n") {
		m := regLineRe.FindStringSubmatch(line)
		if len(m) < 3 {
			continue
		}
		val := ""
		if len(m) >= 4 {
			val = m[3]
		}
		values[strings.ToUpper(m[1])] = RegistryValue{
			Name:  m[1],
			Type:  m[2],
			Value: val,
		}
	}
	return values
}

// RegistryValues resolves names from user registry values over system registry
// values, expanding `%VAR%` on REG_EXPAND_SZ entries against user, system, then env.
// Upstream: apps/p4/plugins/shell-env/login-shell-env.ts:267-291.
func RegistryValues(
	names map[string]struct{},
	user, system map[string]RegistryValue,
	env map[string]string,
) map[string]string {
	lookup := func(name string) (string, bool) {
		upper := strings.ToUpper(name)
		if found, ok := user[upper]; ok {
			return found.Value, true
		}
		if found, ok := system[upper]; ok {
			return found.Value, true
		}
		for k, v := range env {
			if strings.ToUpper(k) == upper {
				return v, true
			}
		}
		return "", false
	}
	values := make(map[string]string)
	for name := range names {
		upper := strings.ToUpper(name)
		found, ok := user[upper]
		if !ok {
			found, ok = system[upper]
		}
		if !ok {
			continue
		}
		val := found.Value
		if found.Type == "REG_EXPAND_SZ" {
			val = regVarRe.ReplaceAllStringFunc(val, func(whole string) string {
				inner := whole[1 : len(whole)-1]
				if expanded, exists := lookup(inner); exists {
					return expanded
				}
				return whole
			})
		}
		values[name] = val
	}
	return values
}

func containsNullByte(s string) bool {
	return strings.IndexByte(s, 0) >= 0
}

func copyEnvSanitized(env map[string]string) map[string]string {
	out := make(map[string]string, len(env))
	for k, v := range env {
		if k == "" || containsNullByte(k) || containsNullByte(v) || strings.ContainsRune(k, '=') {
			continue
		}
		out[k] = v
	}
	return out
}

func envSliceFromMap(env map[string]string) []string {
	out := make([]string, 0, len(env))
	for k, v := range env {
		if k == "" || containsNullByte(k) || containsNullByte(v) || strings.ContainsRune(k, '=') {
			continue
		}
		out = append(out, k+"="+v)
	}
	return out
}

func sanitizeExecInputs(file string, args []string, env map[string]string, cwd string) (string, []string, []string, string, error) {
	if file == "" || containsNullByte(file) {
		return "", nil, nil, "", errors.New("shell-env: the login shell could not start")
	}
	cleanArgs := make([]string, len(args))
	for i, a := range args {
		if containsNullByte(a) {
			return "", nil, nil, "", errors.New("shell-env: the login shell could not start")
		}
		cleanArgs[i] = a
	}
	if containsNullByte(cwd) {
		return "", nil, nil, "", errors.New("shell-env: the login shell could not start")
	}
	cleanCwd := filepath.Clean(cwd)
	if cwd == "" {
		cleanCwd = ""
	}
	return file, cleanArgs, envSliceFromMap(env), cleanCwd, nil
}

func dedupeStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}

type boundedBuffer struct {
	mu    sync.Mutex
	buf   bytes.Buffer
	limit int
	onCap func()
	hit   bool
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.buf.Len()+len(p) > b.limit {
		if !b.hit {
			b.hit = true
			if b.onCap != nil {
				b.onCap()
			}
		}
		return 0, errors.New("shell-env: the login shell printed too much")
	}
	return b.buf.Write(p)
}

func (b *boundedBuffer) Bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]byte, b.buf.Len())
	copy(out, b.buf.Bytes())
	return out
}

func (b *boundedBuffer) overflowed() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.hit
}
