package cli

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
)

const eatUsage = `Usage: pig-roam eat pi-roam|p4|piggy|legacy|<source-dir> [--dry-run] [--to <new-directory>] [--name <import-name>]
       pig-roam migrate pi-roam|p4|piggy|legacy|<source-dir> [same options]

Read upstream ~/.pi/p4 ("pi-roam" / "p4"), legacy ~/.piggy ("piggy"), ~/.pig/piggy ("legacy"), or an explicit PiG Roam directory without running code.
Create an isolated copy under ~/.pig-roam/imports/<name> (or --to). Source stays untouched.
  --name <name>   Subdirectory name under ~/.pig-roam/imports/ (default matches source alias)
  --to <dir>      Explicit destination directory (must be new or match snapshot)
  --include-data  Copy stopped instance SQLite databases (*.sqlite, *.db, -wal, -shm)
  --include-auth  Copy credentials (auth.json, mcp-auth.json, oauth.json, secrets.*) as 0600
  --dry-run       Preview without writing
  --yes           Apply without prompting (required without a terminal)
  --quiet         Suppress normal output; never prompt
  --json          Print one JSON report; never prompt
Use the result with PIG_ROAM_HOME=<dest> or --dir <dest>/<pi>. Omit to return to your previous setup.
`

const (
	eatMaxEntries  = 2048
	eatMaxFile     = 8 << 20
	eatMaxDataFile = 64 << 20
	eatMaxBytes    = 128 << 20
)

type eatOptions struct {
	rawSource string
	source    string
	target    string
	name      string
	preview   bool
	yes       bool
	quiet     bool
	json      bool
	data      bool
	auth      bool
}

type eatItem struct {
	Path   string `json:"path"`
	Action string `json:"action"`
	Reason string `json:"reason,omitempty"`
	data   []byte
	mode   fs.FileMode
}

type eatPlan struct {
	Source      string    `json:"source"`
	Destination string    `json:"destination"`
	Status      string    `json:"status"`
	Items       []eatItem `json:"items"`
	Files       int       `json:"files"`
	Skipped     int       `json:"skipped"`
	Error       string    `json:"error,omitempty"`
	homeInfo    fs.FileInfo
	protected   map[string]fs.FileInfo
	inputs      map[string]fs.FileInfo
	seenEntries int
	totalBytes  int64
}

// RunEat implements `pig-roam eat` / `pig-roam migrate`, importing portable state from
// upstream ~/.pi/p4, legacy ~/.piggy, ~/.pig/piggy, or an explicit directory into an isolated copy.
func RunEat(args []string) int {
	interactive := false
	if info, err := os.Stdin.Stat(); err == nil && (info.Mode()&os.ModeCharDevice) != 0 {
		if outInfo, err := os.Stdout.Stat(); err == nil && (outInfo.Mode()&os.ModeCharDevice) != 0 {
			interactive = true
		}
	}
	return runEat(args, os.Stdin, os.Stdout, os.Stderr, interactive)
}

func runEat(args []string, in io.Reader, out, stderr io.Writer, interactive bool) int {
	if slices.Contains(args, "--help") || slices.Contains(args, "-h") {
		_, _ = io.WriteString(out, eatUsage)
		return 0
	}
	o, err := parseEat(args)
	p := eatPlan{
		Source:      o.source,
		Destination: o.target,
		Items:       []eatItem{},
		protected:   make(map[string]fs.FileInfo),
		inputs:      make(map[string]fs.FileInfo),
	}
	writeJSON := slices.Contains(args, "--json")
	fail := func(code int, ferr error) int {
		if writeJSON {
			p.Status, p.Error = "error", ferr.Error()
			_ = json.NewEncoder(out).Encode(p)
		} else {
			_, _ = fmt.Fprintln(stderr, "pig-roam eat:", ferr)
		}
		return code
	}
	if err != nil {
		return fail(2, err)
	}
	if err := p.inventory(o); err != nil {
		return fail(1, err)
	}
	state, err := p.destination(o.source)
	if err != nil {
		return fail(1, err)
	}
	if !o.quiet && !o.json {
		_, _ = fmt.Fprintf(out, "Source:      %q\n", p.Source)
		_, _ = fmt.Fprintf(out, "Destination: %q\n", p.Destination)
		for _, item := range p.Items {
			_, _ = fmt.Fprintf(out, "  %-6s %q %s\n", item.Action, item.Path, item.Reason)
		}
	}
	switch {
	case state == "conflict":
		return fail(1, errors.New("destination already exists and differs; choose a new directory with --to"))
	case state == "unchanged":
		p.Status = state
	case p.Files == 0:
		p.Status = "nothing to import"
	case o.preview:
		p.Status = "preview"
	default:
		if !o.yes {
			if !interactive || o.json || o.quiet {
				return fail(2, errors.New("use --dry-run to preview or --yes to apply"))
			}
			if _, err := fmt.Fprintf(out, "Import %d files? [y/N] ", p.Files); err != nil {
				return 1
			}
			answer, err := bufio.NewReader(in).ReadString('\n')
			if err != nil || !slices.Contains([]string{"y", "yes"}, strings.ToLower(strings.TrimSpace(answer))) {
				_, _ = fmt.Fprintln(out, "Cancelled. No files written.")
				return 0
			}
		}
		if err := p.publish(o.source); err != nil {
			return fail(1, err)
		}
		p.Status = "imported"
	}
	if o.json {
		if err := json.NewEncoder(out).Encode(p); err != nil {
			return 1
		}
	} else if !o.quiet {
		_, _ = fmt.Fprintf(out, "%s: %d files, %d skipped.\n", p.Status, p.Files, p.Skipped)
		if p.Status == "imported" || p.Status == "unchanged" {
			_, _ = fmt.Fprintf(out, "Use PIG_ROAM_HOME=%q (or --dir <pi-dir>). Omit to return to your previous setup; source stays untouched.\n", p.Destination)
		}
	}
	return 0
}

func parseEat(args []string) (eatOptions, error) {
	var o eatOptions
	for len(args) > 0 {
		arg := args[0]
		args = args[1:]
		switch arg {
		case "--dry-run":
			o.preview = true
		case "--yes":
			o.yes = true
		case "--quiet":
			o.quiet = true
		case "--json":
			o.json = true
		case "--include-data":
			o.data = true
		case "--include-auth":
			o.auth = true
		case "--name", "--to":
			if len(args) == 0 || args[0] == "" || strings.HasPrefix(args[0], "-") {
				return o, errors.New("expected a value after " + arg)
			}
			if arg == "--name" {
				o.name = args[0]
			} else {
				o.target = args[0]
			}
			args = args[1:]
		default:
			if o.rawSource != "" || arg == "" || strings.HasPrefix(arg, "-") {
				return o, errors.New("expected one source (pi-roam, p4, piggy, legacy, or path) and supported options; see pig-roam eat --help")
			}
			o.rawSource = arg
		}
	}
	if o.rawSource == "" {
		return o, errors.New("specify pi-roam, p4, piggy, legacy, or a source directory")
	}
	if o.name != "" && o.target != "" {
		return o, errors.New("cannot specify both --name and --to")
	}

	switch o.rawSource {
	case "p4", "pi-roam":
		o.source = "~/.pi/p4"
	case "piggy":
		o.source = "~/.piggy"
	case "legacy":
		o.source = "~/.pig/piggy"
	default:
		o.source = o.rawSource
	}

	var err error
	o.source, err = expandEatHome(o.source)
	if err == nil {
		o.source, err = filepath.Abs(o.source)
	}
	if err != nil {
		return o, errors.New("cannot locate source directory")
	}

	if o.target == "" {
		name := o.name
		if name == "" {
			switch o.rawSource {
			case "pi-roam":
				name = "pi-roam"
			case "piggy":
				name = "piggy"
			case "legacy":
				name = "legacy"
			default:
				name = "p4"
			}
		}
		if !base.IsPiName(name) {
			return o, fmt.Errorf("invalid import name %q (expected [a-z0-9][a-z0-9_-]{0,31})", name)
		}
		root, err := base.PisRoot()
		if err != nil {
			return o, errors.New("set PIG_ROAM_HOME or pass --to")
		}
		o.target = filepath.Join(root, "imports", name)
	}
	o.target, err = expandEatHome(o.target)
	if err == nil {
		o.target, err = filepath.Abs(o.target)
	}
	if err != nil {
		return o, errors.New("cannot resolve destination")
	}
	return o, nil
}

func expandEatHome(p string) (string, error) {
	if p != "~" && !strings.HasPrefix(p, "~/") && !strings.HasPrefix(p, `~\`) {
		return p, nil
	}
	home := strings.TrimSpace(os.Getenv("HOME"))
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil {
			return "", err
		}
	}
	if p == "~" {
		return home, nil
	}
	return filepath.Join(home, p[2:]), nil
}

func (p *eatPlan) countEntry() error {
	p.seenEntries++
	if p.seenEntries > eatMaxEntries {
		return fmt.Errorf("source exceeds %d inspected entries", eatMaxEntries)
	}
	return nil
}

func (p *eatPlan) skip(path, why string) {
	p.Items = append(p.Items, eatItem{Path: path, Action: "skip", Reason: why})
	p.Skipped++
}

func (p *eatPlan) add(path string, data []byte, mode fs.FileMode, why string) error {
	if p.totalBytes+int64(len(data)) > eatMaxBytes {
		return fmt.Errorf("import exceeds total size limit (%d MiB)", eatMaxBytes>>20)
	}
	p.totalBytes += int64(len(data))
	p.Items = append(p.Items, eatItem{
		Path:   path,
		Action: "copy",
		Reason: why,
		data:   data,
		mode:   mode,
	})
	p.Files++
	return nil
}

func (p *eatPlan) aliasesProtected(info fs.FileInfo, except string) bool {
	if p.homeInfo != nil && except != "." && os.SameFile(info, p.homeInfo) {
		return true
	}
	for name, other := range p.protected {
		if name != except && os.SameFile(info, other) {
			return true
		}
	}
	return false
}

func (p *eatPlan) readRootFile(root *os.Root, rel string, limit int64, destination bool) ([]byte, error) {
	info, err := root.Lstat(rel)
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("not a regular file within the import limit")
	}
	f, err := root.Open(rel)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, errors.New("file changed during discovery")
	}
	if destination {
		if original := p.inputs[rel]; original != nil && os.SameFile(opened, original) || p.aliasesProtected(opened, "") {
			return nil, errors.New("destination aliases a source file")
		}
	} else {
		p.inputs[rel] = opened
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, errors.New("file exceeds import limit or cannot be read")
	}
	return data, nil
}

func (p *eatPlan) inventory(o eatOptions) error {
	srcRoot, err := os.OpenRoot(o.source)
	if err != nil {
		return fmt.Errorf("cannot open source %q: %w", o.source, err)
	}
	defer srcRoot.Close()
	p.homeInfo, err = srcRoot.Stat(".")
	if err != nil {
		return errors.New("cannot identify source directory")
	}
	p.protected["."] = p.homeInfo

	// Protect known top-level entries (including symlinks resolved via os.Stat) so
	// publish() refuses to write back into a linked source resource.
	for _, name := range []string{
		"AGENTS.md", "AGENTS.override.md", "AGENTS.MD", "CLAUDE.md",
		"mcp.json", "auth.json", "mcp-auth.json", "oauth.json",
		"prompts", "skills", "uploads", "plugins", "extensions", "node_modules",
	} {
		if info, serr := os.Stat(filepath.Join(o.source, name)); serr == nil {
			p.protected[name] = info
		}
	}

	rootEntries, err := readRootDirNames(srcRoot, ".")
	if err != nil {
		return fmt.Errorf("cannot read source directory: %w", err)
	}

	reserved := map[string]bool{
		"prompts": true, "skills": true, "uploads": true, "imports": true,
		"plugins": true, "extensions": true, "node_modules": true, ".git": true,
	}

	for _, name := range rootEntries {
		if err := p.countEntry(); err != nil {
			return err
		}
		info, lerr := srcRoot.Lstat(name)
		if lerr != nil {
			p.skip(name, "cannot inspect entry")
			continue
		}
		if (info.Mode() & os.ModeSymlink) != 0 {
			p.skip(name, "symlinks are not imported")
			continue
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			p.skip(name, "non-regular files are not imported")
			continue
		}

		switch name {
		case "AGENTS.md", "AGENTS.override.md", "AGENTS.MD", "CLAUDE.md":
			if info.IsDir() {
				p.skip(name, "expected regular file")
				continue
			}
			data, rerr := p.readRootFile(srcRoot, name, eatMaxFile, false)
			if rerr != nil {
				p.skip(name, rerr.Error())
				continue
			}
			if !utf8.Valid(data) {
				p.skip(name, "not valid UTF-8")
				continue
			}
			if err := p.add(name, data, 0o600, "global instructions"); err != nil {
				return err
			}

		case "mcp.json":
			if info.IsDir() {
				p.skip(name, "expected regular file")
				continue
			}
			data, rerr := p.readRootFile(srcRoot, name, eatMaxFile, false)
			if rerr != nil {
				p.skip(name, rerr.Error())
				continue
			}
			if !isJSONObject(data) {
				p.skip(name, "not a valid JSON object")
				continue
			}
			if err := p.add(name, data, 0o600, "machine MCP configuration"); err != nil {
				return err
			}

		case "auth.json", "mcp-auth.json", "oauth.json":
			if info.IsDir() {
				p.skip(name, "expected regular file")
				continue
			}
			if !o.auth {
				p.skip(name, "credentials require --include-auth")
				continue
			}
			data, rerr := p.readRootFile(srcRoot, name, eatMaxFile, false)
			if rerr != nil {
				p.skip(name, rerr.Error())
				continue
			}
			if !isJSONObject(data) {
				p.skip(name, "invalid JSON credential file")
				continue
			}
			if err := p.add(name, data, 0o600, "credential file (0600)"); err != nil {
				return err
			}

		case "prompts":
			if !info.IsDir() {
				p.skip(name, "expected directory")
				continue
			}
			if err := p.walkTree(srcRoot, name, func(rel string, data []byte) error {
				if !strings.HasSuffix(rel, ".md") {
					p.skip(rel, "only .md prompt templates are imported")
					return nil
				}
				if !utf8.Valid(data) {
					p.skip(rel, "not valid UTF-8")
					return nil
				}
				return p.add(rel, data, 0o600, "prompt template")
			}); err != nil {
				return err
			}

		case "skills":
			if !info.IsDir() {
				p.skip(name, "expected directory")
				continue
			}
			if err := p.walkTree(srcRoot, name, func(rel string, data []byte) error {
				return p.add(rel, data, 0o600, "skill resource")
			}); err != nil {
				return err
			}

		case "uploads":
			if !info.IsDir() {
				p.skip(name, "expected directory")
				continue
			}
			if err := p.walkTree(srcRoot, name, func(rel string, data []byte) error {
				return p.add(rel, data, 0o600, "uploaded attachment")
			}); err != nil {
				return err
			}

		case "plugins", "extensions", "node_modules", ".git":
			p.skip(name, "unreviewed code/extensions are never executed or imported")

		default:
			if info.IsDir() && !reserved[name] && base.IsPiName(name) {
				if err := p.inspectInstance(srcRoot, o, name); err != nil {
					return err
				}
				continue
			}
			p.skip(name, "unsupported top-level entry")
		}
	}
	return nil
}

func (p *eatPlan) walkTree(root *os.Root, start string, onFile func(rel string, data []byte) error) error {
	var walk func(relDir string) error
	walk = func(relDir string) error {
		names, err := readRootDirNames(root, relDir)
		if err != nil {
			return fmt.Errorf("cannot read %s: %w", relDir, err)
		}
		for _, entry := range names {
			if err := p.countEntry(); err != nil {
				return err
			}
			rel := relDir + "/" + entry
			if entry == ".git" || entry == "node_modules" {
				p.skip(rel, "repository/package directory skipped")
				continue
			}
			info, err := root.Lstat(rel)
			if err != nil {
				p.skip(rel, "cannot inspect entry")
				continue
			}
			if (info.Mode() & os.ModeSymlink) != 0 {
				p.skip(rel, "symlinks are not imported")
				continue
			}
			if info.IsDir() {
				if strings.HasPrefix(entry, ".") {
					p.skip(rel, "hidden directory skipped")
					continue
				}
				if err := walk(rel); err != nil {
					return err
				}
				continue
			}
			if !info.Mode().IsRegular() {
				p.skip(rel, "non-regular files are not imported")
				continue
			}
			data, rerr := p.readRootFile(root, rel, eatMaxFile, false)
			if rerr != nil {
				p.skip(rel, rerr.Error())
				continue
			}
			if err := onFile(rel, data); err != nil {
				return err
			}
		}
		return nil
	}
	return walk(start)
}

func (p *eatPlan) inspectInstance(root *os.Root, o eatOptions, name string) error {
	names, err := readRootDirNames(root, name)
	if err != nil {
		return fmt.Errorf("cannot read instance %q: %w", name, err)
	}
	instanceAbs := filepath.Join(o.source, name)
	if info, serr := os.Stat(instanceAbs); serr == nil {
		p.protected[name] = info
	}

	if o.data && hasDatabaseEntries(names) {
		if err := ensureInstanceStopped(instanceAbs, name); err != nil {
			return err
		}
	}

	for _, entry := range names {
		if err := p.countEntry(); err != nil {
			return err
		}
		rel := name + "/" + entry
		info, lerr := root.Lstat(rel)
		if lerr != nil {
			p.skip(rel, "cannot inspect entry")
			continue
		}
		if (info.Mode() & os.ModeSymlink) != 0 {
			p.skip(rel, "symlinks are not imported")
			continue
		}
		if info.IsDir() || !info.Mode().IsRegular() {
			p.skip(rel, "instance subdirectory/non-regular file skipped")
			continue
		}

		switch {
		case entry == "pi.json":
			data, rerr := p.readRootFile(root, rel, eatMaxFile, false)
			if rerr != nil {
				p.skip(rel, rerr.Error())
				continue
			}
			var cfg base.PiConfig
			if err := json.Unmarshal(data, &cfg); err != nil {
				p.skip(rel, "invalid pi.json")
				continue
			}
			if cfg.Port != nil && (*cfg.Port < 1 || *cfg.Port > 65535) {
				p.skip(rel, "pi.json has out-of-range port")
				continue
			}
			if err := p.add(rel, data, 0o600, "instance config"); err != nil {
				return err
			}

		case entry == "secrets.json" || entry == "secrets.db" || entry == "auth.json":
			if !o.auth {
				p.skip(rel, "credentials require --include-auth")
				continue
			}
			data, rerr := p.readRootFile(root, rel, eatMaxFile, false)
			if rerr != nil {
				p.skip(rel, rerr.Error())
				continue
			}
			if err := p.add(rel, data, 0o600, "instance credential (0600)"); err != nil {
				return err
			}

		case isDatabaseEntry(entry):
			if !o.data {
				p.skip(rel, "instance databases require --include-data")
				continue
			}
			data, rerr := p.readRootFile(root, rel, eatMaxDataFile, false)
			if rerr != nil {
				p.skip(rel, rerr.Error())
				continue
			}
			if err := p.add(rel, data, 0o600, "instance database"); err != nil {
				return err
			}

		case strings.HasSuffix(entry, ".sock") || strings.HasSuffix(entry, ".pid") ||
			strings.HasSuffix(entry, ".lock") || strings.HasSuffix(entry, ".log"):
			p.skip(rel, "runtime socket/state not imported")

		default:
			p.skip(rel, "unrecognized instance file skipped")
		}
	}
	return nil
}

func isDatabaseEntry(entry string) bool {
	for _, baseExt := range []string{".sqlite", ".db"} {
		if strings.HasSuffix(entry, baseExt) ||
			strings.HasSuffix(entry, baseExt+"-wal") ||
			strings.HasSuffix(entry, baseExt+"-shm") {
			return true
		}
	}
	return false
}

func hasDatabaseEntries(entries []string) bool {
	for _, e := range entries {
		if isDatabaseEntry(e) {
			return true
		}
	}
	return false
}

func ensureInstanceStopped(instanceDir, name string) error {
	srvReply, err := askServerStatus(instanceDir, 250*time.Millisecond)
	if err != nil {
		return fmt.Errorf("instance %q status check failed before --include-data copy: %w", name, err)
	}
	if st := stateOf(instanceDir, srvReply); st != "stopped" {
		return fmt.Errorf("instance %q is active (%s); stop it before using --include-data", name, st)
	}
	supReply, err := askSupervisorStatus(instanceDir, 250*time.Millisecond)
	if err != nil {
		return fmt.Errorf("instance %q supervisor check failed before --include-data copy: %w", name, err)
	}
	if supReply.Kind != base.ReplyNone {
		return fmt.Errorf("instance %q supervisor is active (%s); stop it before using --include-data", name, supReply.Kind)
	}
	return nil
}

func readRootDirNames(root *os.Root, relDir string) ([]string, error) {
	f, err := root.Open(relDir)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	entries, err := f.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return names, nil
}

func isJSONObject(data []byte) bool {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(data, &obj); err != nil {
		return false
	}
	return obj != nil
}

func (p *eatPlan) parent(source string, create bool) (*os.Root, error) {
	if _, err := os.Stat(source); err != nil {
		return nil, errors.New("source directory no longer exists")
	}
	dir := filepath.Dir(p.Destination)
	var missing []string
	for {
		if _, err := os.Stat(dir); err == nil {
			break
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, errors.New("cannot inspect destination parent")
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return nil, errors.New("cannot resolve destination parent")
		}
		missing = append(missing, filepath.Base(dir))
		dir = parent
	}
	physical, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, errors.New("cannot resolve destination parent")
	}
	root, err := os.OpenRoot(physical)
	if err != nil {
		return nil, errors.New("cannot open destination parent")
	}
	opened, err := root.Stat(".")
	if err != nil || p.aliasesProtected(opened, "") {
		_ = root.Close()
		return nil, errors.New("destination cannot be inside the source directory or a linked resource")
	}
	for _, start := range []string{dir, physical} {
		for path := start; ; path = filepath.Dir(path) {
			info, err := os.Stat(path)
			if err != nil || p.aliasesProtected(info, "") || (path == start && !os.SameFile(opened, info)) {
				_ = root.Close()
				return nil, errors.New("choose a destination outside the source directory and linked resources")
			}
			if filepath.Dir(path) == path {
				break
			}
		}
	}
	if !create && len(missing) > 0 {
		_ = root.Close()
		return nil, nil
	}
	for i := len(missing) - 1; i >= 0; i-- {
		if err := root.Mkdir(missing[i], 0o700); err != nil {
			_ = root.Close()
			return nil, errors.New("cannot create destination parent")
		}
		next, err := root.OpenRoot(missing[i])
		_ = root.Close()
		if err != nil {
			return nil, errors.New("cannot open new destination parent")
		}
		root = next
	}
	return root, nil
}

// destination checks whether p.Destination is missing ("new"), byte-identical to
// the planned snapshot with no extra entries ("unchanged"), or "conflict".
func (p *eatPlan) destination(source string) (string, error) {
	parent, err := p.parent(source, false)
	if err != nil || parent == nil {
		return "new", err
	}
	defer parent.Close()

	name := filepath.Base(p.Destination)
	info, err := parent.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return "new", nil
	}
	if err != nil || !info.IsDir() || p.Files == 0 || p.aliasesProtected(info, "") {
		return "conflict", nil
	}
	root, err := parent.OpenRoot(name)
	if err != nil {
		return "", errors.New("cannot inspect destination")
	}
	defer root.Close()

	children := make(map[string]map[string]struct{})
	addChild := func(dir, child string) {
		if children[dir] == nil {
			children[dir] = make(map[string]struct{})
		}
		children[dir][child] = struct{}{}
	}
	for _, item := range p.Items {
		if item.Action != "copy" {
			continue
		}
		slashRel := filepath.ToSlash(item.Path)
		parts := strings.Split(slashRel, "/")
		for i := 0; i < len(parts)-1; i++ {
			dir := "."
			if i > 0 {
				dir = strings.Join(parts[:i], "/")
			}
			addChild(dir, parts[i])
		}
		parentDir := "."
		if len(parts) > 1 {
			parentDir = strings.Join(parts[:len(parts)-1], "/")
		}
		addChild(parentDir, parts[len(parts)-1])

		for i := 1; i < len(parts); i++ {
			sub := strings.Join(parts[:i], "/")
			dinfo, derr := root.Lstat(sub)
			if derr != nil || !dinfo.IsDir() {
				return "conflict", nil
			}
		}
		data, rerr := p.readRootFile(root, item.Path, int64(len(item.data)), true)
		if rerr != nil || !bytes.Equal(data, item.data) {
			return "conflict", nil
		}
	}

	for dir, wantChildren := range children {
		f, oerr := root.Open(dir)
		if oerr != nil {
			return "conflict", nil
		}
		entries, rerr := f.ReadDir(len(wantChildren) + 1)
		_ = f.Close()
		if (rerr != nil && !errors.Is(rerr, io.EOF)) || len(entries) != len(wantChildren) {
			return "conflict", nil
		}
	}
	return "unchanged", nil
}

func (p *eatPlan) publish(source string) error {
	parent, err := p.parent(source, true)
	if err != nil {
		return err
	}
	defer parent.Close()

	var token [8]byte
	if _, err := rand.Read(token[:]); err != nil {
		return errors.New("cannot generate staging directory name")
	}
	stage := ".pig-roam-import-" + hex.EncodeToString(token[:])
	if err := parent.Mkdir(stage, 0o700); err != nil {
		return errors.New("cannot create private staging directory")
	}
	published := false
	defer func() {
		if !published {
			_ = parent.RemoveAll(stage)
		}
	}()

	for _, item := range p.Items {
		if item.Action != "copy" {
			continue
		}
		file := filepath.Join(stage, filepath.FromSlash(item.Path))
		if err := parent.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			return errors.New("cannot stage resource directory")
		}
		mode := item.mode
		if mode == 0 {
			mode = 0o600
		}
		f, err := parent.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
		if err != nil {
			return errors.New("cannot stage resource; check for colliding filenames")
		}
		_, writeErr := f.Write(item.data)
		closeErr := f.Close()
		if writeErr != nil || closeErr != nil {
			return errors.New("cannot write staged resource")
		}
	}

	name := filepath.Base(p.Destination)
	if _, err := parent.Lstat(name); !errors.Is(err, fs.ErrNotExist) {
		return errors.New("destination appeared during import; choose another directory")
	}
	if err := parent.Rename(stage, name); err != nil {
		return errors.New("cannot publish import; destination may have changed")
	}
	published = true
	return nil
}
