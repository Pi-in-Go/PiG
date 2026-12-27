package plugins

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins/model"
)

// Ports packages/chord/src/node/plugins/install.ts. Installing (slice 7c §5, decision "Slice 7c's points" (3); slice 12
// §5, decision "`chord.plugins` is a package's manifest of plugins"): a plugin's npm dependencies as coding-agent installs a
// package's (`npm install` in the plugin's real directory without dev dependencies, host peers or lifecycle scripts; the
// command overridable), and new plugins from git (a shallow clone of a ref) or npm (a packed tarball extracted), each staged
// in a hidden directory of the root, checked as discovery sees it, then renamed into place. Nothing a source supplies reaches
// git or npm as an option: refs, URLs and names starting with `-` are refused, and positional arguments follow `--`.
//
// Every upstream `await` of a child process or file system call is a blocking call here that returns its error; an abort of
// ctx kills the running child (SIGTERM, as Node's `spawn` signal does) and the call returns the abort's reason
// (context.Cause).

// InstallOptions is what installs take: the npm command (`["npm"]` by default, e.g. `["pnpm"]`); git and tar are run as
// `git`, `tar`. A nil NpmCommand is upstream's undefined (npm); an empty, non-nil one is refused.
type InstallOptions struct {
	NpmCommand []string
}

// InstallPluginOptions is what InstallPlugin takes besides the source and the root.
type InstallPluginOptions struct {
	InstallOptions
	// Kinds are the app's facet kinds: a package whose top has a facet file is one plugin (none by default).
	Kinds []string
	// Roots are every root of the app: a new plugin named like one in any of them is refused (`[root]` when nil).
	Roots []model.PluginRoot
}

// FetchOptions is what FetchPlugin takes besides the source: the npm command, and the most bytes an npm package may
// unpack to.
type FetchOptions struct {
	InstallOptions
	// MaxUnpackedBytes is the most bytes an npm package's archive may hold decompressed (its entries with their tar
	// headers: the most extracting it can write, a little more than npm's unpackedSize): a larger one is refused before
	// it is extracted. Nil: no bound.
	MaxUnpackedBytes *int64
}

// FetchRefusedReason is why FetchPlugin refused a source before writing anything of it.
type FetchRefusedReason string

const (
	// FetchRefusedUnpackedTooLarge indicates an npm package whose decompressed archive exceeds MaxUnpackedBytes.
	FetchRefusedUnpackedTooLarge FetchRefusedReason = "unpacked_too_large"
)

// FetchRefused is returned by FetchPlugin when it refuses a source by what it holds, before anything of it is written.
type FetchRefused struct {
	Reason  FetchRefusedReason
	Max     int64
	Message string
}

func (e *FetchRefused) Error() string { return e.Message }

// PluginSourceKind tags a PluginSource: a git repository or an npm package.
type PluginSourceKind string

const (
	// PluginSourceGit installs from a git repository at a ref (branch, tag or commit).
	PluginSourceGit PluginSourceKind = "git"
	// PluginSourceNpm installs from an npm package at a version.
	PluginSourceNpm PluginSourceKind = "npm"
)

// PluginSource is where InstallPlugin installs from: a git repository at a ref (a branch, tag or commit), or an npm package.
// Upstream's `{ kind: "git", git, ref } | { kind: "npm", npm, version }`.
type PluginSource struct {
	Kind    PluginSourceKind
	Git     string
	Ref     string
	Npm     string
	Version string
}

// installArgs is the install's arguments: production dependencies only, no host peers, no scripts, no audit or funding
// notes.
var installArgs = []string{"install", "--omit=dev", "--legacy-peer-deps", "--ignore-scripts", "--no-audit", "--no-fund"}

// InstallDependencies installs plugin's `dependencies` into its own `node_modules` (`npm install --omit=dev
// --legacy-peer-deps --ignore-scripts --no-audit --no-fund` in its real directory; git dependencies with a ref are npm's).
// It blocks until the command ends and returns an error carrying the command's output when it fails, and the abort's reason
// (context.Cause) when ctx aborts (the command is killed). A single-file plugin has nothing to install.
func InstallDependencies(plugin model.Plugin, ctx context.Context, options InstallOptions) error {
	if plugin.Layout == model.LayoutFile {
		return errors.New(`plugin "` + plugin.Name + `": a single-file plugin has no package.json`)
	}
	command, prefix, err := npmCommandOf(options)
	if err != nil {
		return err
	}
	return runCommand(command, append(append([]string{}, prefix...), installArgs...), plugin.Dir, `plugin "`+plugin.Name+`": `+command+" install", ctx)
}

// InstallPlugin installs new plugins into root from source, then their dependencies: from git, a shallow clone of the ref
// into `<root>/<repository name>`; from npm, the packed package extracted into `<root>/<name>`. The package's plugins are its
// `chord.plugins` folders, else by convention (discovery's rules). Returns their names. Refused: a source option (`-…`), an
// invalid name, an existing directory (no updating in place: install another ref, or delete and install), a package discovery
// reports a problem in or finds no plugin in, a plugin name another plugin of options.Roots has. Only what this install
// created is removed on failure. It blocks until the install ends.
func normalizePluginSource(source PluginSource) PluginSource {
	if source.Kind == "" {
		hasGit := source.Git != ""
		hasNpm := source.Npm != ""
		switch {
		case hasGit && !hasNpm:
			source.Kind = PluginSourceGit
		case hasNpm && !hasGit:
			source.Kind = PluginSourceNpm
		}
	}
	return source
}

func InstallPlugin(source PluginSource, root string, ctx context.Context, options InstallPluginOptions) ([]string, error) {
	source = normalizePluginSource(source)
	name, err := targetName(source)
	if err != nil {
		return nil, err
	}
	if err := removeStaleStaging(root); err != nil {
		return nil, err
	}
	made, err := claim(root, name)
	if err != nil {
		return nil, err
	}
	var staging string
	names, err := func() ([]string, error) {
		// Hidden: discovery skips it while it is staged; in the root: the rename stays on one file system.
		var err error
		staging, err = os.MkdirTemp(root, stagingPrefix)
		if err != nil {
			return nil, err
		}
		staged := filepath.Join(staging, "package")
		if err := FetchPlugin(source, staged, ctx, FetchOptions{InstallOptions: options.InstallOptions}); err != nil {
			return nil, err
		}
		if err := checkPackage(staged, made.target, root, ctx, options); err != nil {
			return nil, err
		}
		// The claimed directory is empty: renaming onto it moves the package into place in one step. Windows renames onto
		// no existing directory: there the claim is released first (a concurrent install of the name may then win).
		if runtime.GOOS == "windows" {
			if err := os.Remove(made.target); err != nil {
				return nil, err
			}
		}
		// `os.Rename` refuses an existing directory target on every platform; Node's `rename` is rename(2), which replaces an
		// empty one.
		if err := syscall.Rename(staged, made.target); err != nil {
			err = &os.LinkError{Op: "rename", Old: staged, New: made.target, Err: err}
			return nil, err
		}
		discovery, err := model.DiscoverPackage(made.target, atRoot(root, options), ctx)
		if err != nil {
			return nil, err
		}
		for _, plugin := range discovery.Plugins {
			if err := InstallDependencies(plugin, ctx, options.InstallOptions); err != nil {
				return nil, err
			}
		}
		names := make([]string, 0, len(discovery.Plugins))
		for _, plugin := range discovery.Plugins {
			names = append(names, plugin.Name)
		}
		return names, nil
	}()
	if err != nil {
		// A removal that fails replaces the install's error, as a throw in upstream's `catch` does.
		if removeErr := os.RemoveAll(made.target); removeErr != nil {
			err = removeErr
		} else if made.scope != "" {
			// Not empty or gone: left, as upstream's `.catch(() => {})` leaves it.
			_ = os.Remove(made.scope)
		}
		names = nil
	}
	// `finally`: a removal that fails replaces the result or the error.
	if staging != "" {
		if removeErr := os.RemoveAll(staging); removeErr != nil {
			return nil, removeErr
		}
	}
	return names, err
}

// FetchPlugin fetches source's repository into dir (made here: its parent must exist, it must not; a relative one from
// the working directory) and does nothing else: no discovery, no naming, no dependencies, nothing of the repository read
// or run. From git a shallow fetch of the ref, checked out; from npm the packed package (`npm pack --ignore-scripts`,
// in a hidden folder beside dir, removed after), refused when its archive holds more than options.MaxUnpackedBytes
// decompressed (*FetchRefused, reason unpacked_too_large), then extracted. On a failure or an abort (returning
// context.Cause) the folder it made is removed, every command's process group killed and awaited first.
func FetchPlugin(source PluginSource, dir string, ctx context.Context, options FetchOptions) error {
	source = normalizePluginSource(source)
	if err := refuseSource(source, "fetchPlugin"); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	target, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	// Claimed first: an existing folder refuses the fetch (and of two fetches into one folder one wins) before anything
	// could remove it.
	if err := os.Mkdir(target, 0o777); err != nil {
		return err
	}
	var fetchErr error
	if source.Kind == PluginSourceGit {
		fetchErr = clone(source.Git, source.Ref, target, ctx)
	} else {
		fetchErr = unpack(source.Npm, source.Version, target, ctx, options)
	}
	if fetchErr == nil && ctx.Err() != nil {
		fetchErr = context.Cause(ctx)
	}
	if fetchErr != nil {
		if removeErr := os.RemoveAll(target); removeErr != nil {
			return removeErr
		}
		return fetchErr
	}
	return nil
}

// stagingPrefix is the prefix of an install's staging directory in a root (hidden: discovery skips it).
const stagingPrefix = ".chord-install-"

// staleAfter is how old a staging directory must be to count as left over by a crashed install.
const staleAfter = 60 * time.Minute

// removeStaleStaging removes staging directories in root an install crashed out of (older than an hour).
func removeStaleStaging(root string) error {
	entries, err := os.ReadDir(root)
	if err != nil {
		// `readdir(root).catch(() => [])`.
		return nil
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	slices.SortFunc(names, model.CompareUTF16)
	for _, name := range names {
		if !strings.HasPrefix(name, stagingPrefix) {
			continue
		}
		path := filepath.Join(root, name)
		info, err := os.Stat(path)
		if err == nil && time.Since(info.ModTime()) > staleAfter {
			if err := os.RemoveAll(path); err != nil {
				return err
			}
		}
	}
	return nil
}

// npmNamePattern matches an npm package name, scoped or not.
var npmNamePattern = regexp.MustCompile(`^(?:@[a-z0-9~-][a-z0-9._~-]*/)?[a-z0-9~-][a-z0-9._~-]*$`)

// refuseSource returns an error (starting "<caller>: ") when a value of source could reach git or npm as an option
// (empty, or starting with `-`), or its npm package name is none.
func refuseSource(source PluginSource, caller string) error {
	option := func(value, what string) error {
		if value == "" || strings.HasPrefix(value, "-") {
			return errors.New(caller + ": " + what + ` "` + value + `" is refused`)
		}
		return nil
	}
	switch source.Kind {
	case PluginSourceGit:
		if err := option(source.Git, "repository"); err != nil {
			return err
		}
		return option(source.Ref, "ref")
	case PluginSourceNpm:
		if err := option(source.Npm, "package"); err != nil {
			return err
		}
		if err := option(source.Version, "version"); err != nil {
			return err
		}
		if !npmNamePattern.MatchString(source.Npm) {
			return errors.New(caller + `: "` + source.Npm + `" is not an npm package name`)
		}
		return nil
	default:
		return fmt.Errorf("%s: source kind %q is refused", caller, source.Kind)
	}
}

// targetName is the directory name a source installs into: the repository's name, or the package's (validated) name.
func targetName(source PluginSource) (string, error) {
	if err := refuseSource(source, "installPlugin"); err != nil {
		return "", err
	}
	if source.Kind == PluginSourceGit {
		name := strings.TrimSuffix(nodeBasename(strings.TrimRight(source.Git, "/")), ".git")
		if name == "" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "-") || !host.IsPluginName(name) {
			return "", errors.New(`installPlugin: "` + source.Git + `" names no repository directory a plugin may be named by`)
		}
		return name, nil
	}
	if !host.IsPluginName(source.Npm) {
		return "", errors.New(`installPlugin: "` + source.Npm + `" can't name a plugin's folder`)
	}
	return source.Npm, nil
}

// nodeBasename is Node's `path.basename(path)`: the last element of a path, ignoring trailing separators.
func nodeBasename(path string) string {
	separators := "/"
	if os.PathSeparator == '\\' {
		separators = `/\`
	}
	path = strings.TrimRight(path, separators)
	return path[strings.LastIndexAny(path, separators)+1:]
}

// claimed is what a claim created: the target directory and, when it made one, its scope directory.
type claimed struct {
	target string
	scope  string
}

// claim creates `<root>/<name>` (and a scope directory `<root>/@scope` it needs) without a recursive make, so an existing
// one refuses the install and a concurrent install of the same name loses here; it returns what it created.
func claim(root, name string) (claimed, error) {
	target := filepath.Join(root, name)
	made := claimed{target: target}
	if strings.HasPrefix(name, "@") {
		dir := filepath.Dir(target)
		err := os.Mkdir(dir, 0o777)
		if err == nil {
			made.scope = dir
		} else if !errors.Is(err, fs.ErrExist) {
			return claimed{}, err
		}
	}
	if err := os.Mkdir(target, 0o777); err != nil {
		if made.scope != "" {
			// `rmdir(scope).catch(() => {})`.
			_ = os.Remove(made.scope)
		}
		if errors.Is(err, fs.ErrExist) {
			return claimed{}, errors.New("installPlugin: " + target + " exists already")
		}
		return claimed{}, err
	}
	return made, nil
}

// atRoot is the root a package is discovered as part of.
func atRoot(root string, options InstallPluginOptions) model.RootContext {
	return model.RootContext{Root: root, Required: false, Kinds: options.Kinds}
}

// checkPackage checks the package staged at staged (going to target): discovery reports no problem in it, finds a plugin,
// and none of its plugins' names is taken in the app's roots.
func checkPackage(staged, target, root string, ctx context.Context, options InstallPluginOptions) error {
	discovery, err := model.DiscoverPackage(staged, atRoot(root, options), ctx)
	if err != nil {
		return err
	}
	if len(discovery.Problems) > 0 {
		problem := discovery.Problems[0]
		// Discovery reports paths under the staged directory's real path (a root reached through a link, or by a Windows
		// short name, spells it otherwise), so that is the prefix the target replaces.
		real, err := model.Realpath(staged)
		if err != nil {
			return err
		}
		return errors.New("installPlugin: " + strings.Replace(problem.Path, real, target, 1) + ": " + problem.Error)
	}
	if len(discovery.Plugins) == 0 {
		return errors.New("installPlugin: " + target + " holds no plugin")
	}
	roots := options.Roots
	if roots == nil {
		roots = []model.PluginRoot{{Path: root}}
	}
	installed, err := model.DiscoverPlugins(roots, model.DiscoveryOptions{Kinds: options.Kinds}, ctx)
	if err != nil {
		return err
	}
	// Shadowed plugins too: the install's own empty claim of its directory may shadow a plugin of a later root of its
	// stack, which it would displace.
	taken := make([]model.Plugin, 0, len(installed.Plugins)+len(installed.Shadowed))
	taken = append(taken, installed.Plugins...)
	for _, s := range installed.Shadowed {
		taken = append(taken, s.Plugin)
	}
	for _, plugin := range discovery.Plugins {
		if i := slices.IndexFunc(taken, func(each model.Plugin) bool { return each.Name == plugin.Name }); i >= 0 {
			return errors.New(`installPlugin: plugin "` + plugin.Name + `" is in ` + taken[i].Dir + " already")
		}
	}
	return nil
}

// npmCommandOf is the npm command of options and its leading arguments.
func npmCommandOf(options InstallOptions) (string, []string, error) {
	command := options.NpmCommand
	if command == nil {
		command = []string{"npm"}
	}
	if len(command) == 0 {
		return "", nil, errors.New("npmCommand is empty")
	}
	return command[0], command[1:], nil
}

// clone is a shallow clone of ref (a branch, tag or commit) of url into dir (empty), detached at it.
func clone(url, ref, dir string, ctx context.Context) error {
	what := "git clone of " + url + " at " + ref
	if err := runCommand("git", []string{"init", "--quiet"}, dir, what, ctx); err != nil {
		return err
	}
	if err := runCommand("git", []string{"fetch", "--quiet", "--depth", "1", "--", url, ref}, dir, what, ctx); err != nil {
		return err
	}
	return runCommand("git", []string{"-c", "advice.detachedHead=false", "checkout", "--quiet", "FETCH_HEAD", "--"}, dir, what, ctx)
}

// unpack is npm package name at version packed (`npm pack`, its scripts not run) into a hidden folder beside dir,
// refused when its archive holds more than options.MaxUnpackedBytes decompressed, and extracted into dir (empty); the
// packed folder is removed. npm's output is not read: the folder holds the one tarball it packed.
func unpack(name, version, dir string, ctx context.Context, options FetchOptions) error {
	command, prefix, err := npmCommandOf(options.InstallOptions)
	if err != nil {
		return err
	}
	packed, err := os.MkdirTemp(filepath.Dir(dir), ".chord-pack-")
	if err != nil {
		return err
	}
	defer func() {
		_ = os.RemoveAll(packed)
	}()
	what := command + " pack " + name + "@" + version
	args := append(append([]string{}, prefix...), "pack", "--ignore-scripts", "--pack-destination", packed, "--", name+"@"+version)
	if err := runCommand(command, args, packed, what, ctx); err != nil {
		return err
	}
	entries, err := os.ReadDir(packed)
	if err != nil {
		return err
	}
	var tarballs []string
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".tgz") {
			tarballs = append(tarballs, entry.Name())
		}
	}
	if len(tarballs) != 1 {
		return fmt.Errorf("%s: packed %d tarballs, not one", what, len(tarballs))
	}
	file := filepath.Join(packed, tarballs[0])
	if options.MaxUnpackedBytes != nil {
		max := *options.MaxUnpackedBytes
		size, err := archiveSize(file, max, what, ctx)
		if err != nil {
			return err
		}
		if size > max {
			return &FetchRefused{
				Reason:  FetchRefusedUnpackedTooLarge,
				Max:     max,
				Message: fmt.Sprintf("%s: unpacks to more than %d bytes", what, max),
			}
		}
	}
	// pig divergence (D616): the archive and the destination are named relative to the pack directory (tar's cwd; dir is its sibling), where Pi passes join(packed, basename) and dir; GNU tar reads an archive `C:\...` as host `C`, and resolves a `-C C:\...` against its cwd, so both fail.
	relFile := "./" + tarballs[0]
	return runCommand("tar", []string{"-xzf", relFile, "--strip-components=1", "-C", "../" + filepath.Base(dir)}, packed, "extracting "+name, ctx)
}

// archiveSize returns the bytes the gzipped archive file holds decompressed, reading until past max (then returning the
// count so far): the most extracting it can write, whatever its tar headers say. The file is closed before returning.
func archiveSize(file string, max int64, what string, ctx context.Context) (int64, error) {
	if ctx.Err() != nil {
		return 0, context.Cause(ctx)
	}
	f, err := os.Open(file)
	if err != nil {
		return 0, fmt.Errorf("%s: the packed archive can't be read: %w", what, err)
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		if ctx.Err() != nil {
			return 0, context.Cause(ctx)
		}
		return 0, fmt.Errorf("%s: the packed archive can't be read: %w", what, err)
	}
	defer func() { _ = gz.Close() }()
	var total int64
	buf := make([]byte, 32*1024)
	for {
		if ctx.Err() != nil {
			return 0, context.Cause(ctx)
		}
		n, readErr := gz.Read(buf)
		total += int64(n)
		if total > max {
			return total, nil
		}
		if errors.Is(readErr, io.EOF) {
			return total, nil
		}
		if readErr != nil {
			if ctx.Err() != nil {
				return 0, context.Cause(ctx)
			}
			return 0, fmt.Errorf("%s: the packed archive can't be read: %w", what, readErr)
		}
	}
}
