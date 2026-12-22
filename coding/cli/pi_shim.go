package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/Pi-in-Go/PiG/internal/fspublish"
)

const (
	piShimModeEnv = "PIG_PI_SHIM"
	piShimDirEnv  = "PIG_PI_SHIM_DIR"
	piShimExeEnv  = "PIG_PI_SHIM_EXE"
	piShimPrefix  = "pig-pi-"
)

func validPiShimMode(mode string) bool {
	return mode == "pig" || mode == "pi" || mode == "off"
}

// pig additive (D670): only the session CLI changes its environment. A nested invocation owns a fresh link, never its parent's directory, and can override the inherited selection with pi or off.
func startPiShim(mode, binary string) (func(), error) {
	inherited := os.Getenv(piShimModeEnv) //perf:ok once per CLI start
	if mode == "" {
		mode = inherited
	}
	if mode == "" {
		return nil, nil
	}
	if !validPiShimMode(mode) {
		return nil, fmt.Errorf("%s requires pig, pi, or off", piShimModeEnv)
	}
	parent := os.Getenv(piShimDirEnv) //perf:ok once per CLI start
	if mode == "off" && parent == "" && (inherited == "" || inherited == mode) {
		return nil, nil
	}
	path := os.Getenv("PATH") //perf:ok once per CLI start
	if filepath.IsAbs(parent) && strings.HasPrefix(filepath.Base(parent), piShimPrefix) {
		// Remove only the entry we inserted, preserving quoted Windows entries byte for byte.
		dirs := strings.Split(path, string(os.PathListSeparator))
		path = strings.Join(slices.DeleteFunc(dirs, func(dir string) bool { return dir == parent }), string(os.PathListSeparator))
	}
	var dir string
	if mode != "off" {
		if !filepath.IsAbs(binary) {
			return nil, fmt.Errorf("--pi-shim: cannot resolve the running executable")
		}
		var err error
		if mode == "pi" {
			path, err = upstreamPiPath(path, binary)
		} else {
			dir, err = makePiShim(binary)
			if err == nil {
				if path != "" {
					path = string(os.PathListSeparator) + path
				}
				path = dir + path
			}
		}
		if err != nil {
			return nil, fmt.Errorf("--pi-shim=%s: %w", mode, err)
		}
	}

	type variable struct {
		key, value string
		set        bool
	}
	var saved []variable
	stop := sync.OnceFunc(func() {
		for _, v := range saved {
			if v.set {
				_ = os.Setenv(v.key, v.value)
			} else {
				_ = os.Unsetenv(v.key)
			}
		}
		if dir != "" {
			if err := os.RemoveAll(dir); err != nil {
				fmt.Fprintf(os.Stderr, "pig: removing pi shim: %v\n", err)
			}
		}
	})
	changes := [][2]string{{"PATH", path}, {piShimModeEnv, mode}, {piShimDirEnv, dir}}
	if runtime.GOOS == "windows" && mode != "off" {
		// cmd.exe and libuv otherwise try the project's own executable before PATH.
		changes = append(changes, [2]string{"NoDefaultCurrentDirectoryInExePath", "1"}, [2]string{piShimExeEnv, binary})
	}
	for _, change := range changes {
		key, value := change[0], change[1]
		old, set := os.LookupEnv(key) //perf:ok once per CLI start
		if old == value {
			continue
		}
		saved = append(saved, variable{key, old, set})
		if err := os.Setenv(key, value); err != nil {
			stop()
			return nil, fmt.Errorf("--pi-shim: setting %s: %w", key, err)
		}
	}
	return stop, nil
}

func makePiShim(binary string) (string, error) {
	base := os.TempDir()
	if !filepath.IsAbs(base) || strings.ContainsRune(base, os.PathListSeparator) {
		return "", fmt.Errorf("temporary directory %q is not an absolute PATH entry", base)
	}
	dir, err := os.MkdirTemp(base, piShimPrefix)
	if err != nil {
		return "", err
	}
	if runtime.GOOS == "windows" {
		// Native Node spawn and extensions that search explicitly for pi.exe cannot launch an npm-style batch file. Windows may disallow symlinks or keep TEMP on another volume.
		name := filepath.Join(dir, "pi.exe")
		if err = os.Symlink(binary, name); err != nil {
			err = fspublish.LinkOrCopy(binary, name)
		}
		if err == nil {
			// Some Windows callers explicitly request the npm spelling rather than searching for an executable.
			err = os.WriteFile(filepath.Join(dir, "pi.cmd"), []byte("@setlocal DisableDelayedExpansion\r\n@\"%~dp0pi.exe\" %*\r\n"), 0o600)
		}
	} else {
		err = os.Symlink(binary, filepath.Join(dir, "pi"))
	}
	if err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	return dir, nil
}

// piShimExecutable recognizes only a private Windows alias of the same binary. The cross-volume copy needs a content check; a link needs only a file ID check.
func piShimExecutable(resolved string) string {
	if runtime.GOOS != "windows" || !strings.EqualFold(filepath.Base(resolved), "pi.exe") {
		return resolved
	}
	dir := os.Getenv(piShimDirEnv)      //perf:ok once per CLI start, on Windows, and only for a binary named pi.exe
	original := os.Getenv(piShimExeEnv) //perf:ok once per CLI start, on Windows, and only for a binary named pi.exe
	if !strings.HasPrefix(filepath.Base(dir), piShimPrefix) || !filepath.IsAbs(original) {
		return resolved
	}
	actual, err := filepath.EvalSymlinks(dir)
	if err != nil || !strings.EqualFold(filepath.Dir(resolved), actual) {
		return resolved
	}
	a, err := os.Stat(resolved) //perf:ok once per CLI start, on Windows, and only for a binary named pi.exe
	if err != nil {
		return resolved
	}
	b, err := os.Stat(original) //perf:ok once per CLI start, on Windows, and only for a binary named pi.exe
	if err != nil || !sameExecutableFile(resolved, a, original, b, nil) {
		return resolved
	}
	return original
}

// sameExecutableFile reports whether two paths refer to the same binary, falling back to content identity for cross-volume Windows copies.
func sameExecutableFile(aPath string, aInfo os.FileInfo, bPath string, bInfo os.FileInfo, bHash *string) bool {
	if os.SameFile(aInfo, bInfo) {
		return true
	}
	if runtime.GOOS != "windows" || !aInfo.Mode().IsRegular() || !bInfo.Mode().IsRegular() || aInfo.Size() != bInfo.Size() {
		return false
	}
	if bHash != nil && *bHash == "" {
		sum, err := fileSHA256(bPath)
		if err != nil {
			return false
		}
		*bHash = sum
	}
	y := ""
	if bHash != nil {
		y = *bHash
	} else {
		var err error
		if y, err = fileSHA256(bPath); err != nil {
			return false
		}
	}
	x, err := fileSHA256(aPath)
	return err == nil && x == y
}

// upstreamPiPath leaves the selected program in its installation directory: npm launchers resolve resources relative to $0 or %~dp0. Never probe a project executable by running it. Keep the other tools from a directory containing a self-link available after the real Pi.
func upstreamPiPath(path, binary string) (string, error) {
	self, err := os.Stat(binary) //perf:ok once per CLI start, and only with --pi-shim=pi
	if err != nil {
		return "", err
	}
	cwd, err := os.Stat(".") //perf:ok once per CLI start, and only with --pi-shim=pi
	if err != nil {
		return "", err
	}
	dirs := filepath.SplitList(path)
	safe := dirs[:0]
	var shadowed []string
	var program, selfHash string
	for i, dir := range dirs {
		if !filepath.IsAbs(dir) || strings.ContainsRune(dir, os.PathListSeparator) {
			continue
		}
		if info, err := os.Stat(dir); err != nil || os.SameFile(cwd, info) { //perf:ok once per CLI start, and only with --pi-shim=pi
			continue
		}
		name, err := exec.LookPath(filepath.Join(dir, "pi"))
		if err == nil {
			info, err := os.Stat(name) //perf:ok once per CLI start, and only with --pi-shim=pi
			if err != nil || !info.Mode().IsRegular() {
				continue
			}
			if sameExecutableFile(name, info, binary, self, &selfHash) {
				shadowed = append(shadowed, dir)
				continue
			}
			if runtime.GOOS != "windows" || strings.EqualFold(filepath.Ext(name), ".exe") {
				// No later entry affects lookup. Move self-links just behind the selected executable, not behind unrelated tools.
				safe = append(safe, dir)
				safe = append(safe, shadowed...)
				return strings.Join(append(safe, dirs[i+1:]...), string(os.PathListSeparator)), nil
			}
			program = name
		}
		safe = append(safe, dir)
	}
	if program == "" {
		return "", fmt.Errorf("no upstream pi executable on PATH distinct from %s", binary)
	}
	// Node's native Windows spawn skips .cmd files. It must not fall through a real npm launcher to a pi.exe alias of PiG.
	return strings.Join(safe, string(os.PathListSeparator)), nil
}
