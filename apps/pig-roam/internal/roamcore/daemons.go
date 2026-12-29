// This file ports upstream apps/p4/src/daemons.ts: locating pi-env daemons
// from P4_PI_ENV_DAEMONS, a checkout's cargo target builds (release then debug,
// for this machine only), or the installed pi-env package's bin/ directory.
package roamcore

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// PiEnvDaemonsEnv is the environment variable overriding daemon lookup.
const PiEnvDaemonsEnv = "P4_PI_ENV_DAEMONS"

// System identifies a target OS and CPU architecture as pi-env's bin/ names them.
type System struct {
	Platform string // "linux" | "android" | "darwin" | "windows"
	Arch     string // "x64" | "arm64"
}

// DaemonPlaces configures where DaemonsOf searches for pi-env daemons.
// Named is a pointer to distinguish an unset variable (nil) from an explicitly
// set empty string (""), which must be rejected.
type DaemonPlaces struct {
	Named     *string
	Checkout  string
	Installed string
	System    *System
}

// PiEnvDaemons provides resolved pi-env daemon paths for this machine and
// remote systems (upstream PiEnvDaemons).
type PiEnvDaemons struct {
	// Local is this machine's daemon path, or "" if none is found.
	Local string
	forFn func(System) string
}

// For returns the daemon path for system, or "" if none is found.
func (d *PiEnvDaemons) For(system System) string {
	if d == nil || d.forFn == nil {
		return ""
	}
	return d.forFn(system)
}

// SystemOf converts Node-style platform and arch names to a pi-env System
// (upstream apps/p4/src/daemons.ts:82-87). Returns (zero, false) for
// unsupported platforms or architectures.
func SystemOf(platform, arch string) (System, bool) {
	named := platform
	if named == "win32" {
		named = "windows"
	}
	switch named {
	case "linux", "android", "darwin", "windows":
	default:
		return System{}, false
	}
	switch arch {
	case "x64", "arm64":
	default:
		return System{}, false
	}
	return System{Platform: named, Arch: arch}, true
}

// SystemOfGo converts Go's runtime.GOOS / runtime.GOARCH to a pi-env System.
func SystemOfGo(goos, goarch string) (System, bool) {
	arch := goarch
	if arch == "amd64" {
		arch = "x64"
	}
	return SystemOf(goos, arch)
}

// PiEnvDaemonsFromEnv resolves pi-env daemons using P4_PI_ENV_DAEMONS and the
// given installed pi-env package root (empty if pi-env is not installed).
func PiEnvDaemonsFromEnv(packageRoot string) (*PiEnvDaemons, error) {
	var named *string
	if val, ok := os.LookupEnv(PiEnvDaemonsEnv); ok {
		named = &val
	}
	var checkout, installed string
	if packageRoot != "" {
		checkout = filepath.Join(packageRoot, "daemon", "target")
		installed = filepath.Join(packageRoot, "bin")
	}
	var sys *System
	if s, ok := SystemOfGo(runtime.GOOS, runtime.GOARCH); ok {
		sys = &s
	}
	return DaemonsOf(DaemonPlaces{
		Named:     named,
		Checkout:  checkout,
		Installed: installed,
		System:    sys,
	})
}

// DaemonsOf resolves pi-env daemons from places (upstream daemonsOf):
//   - If places.Named != nil, it is validated first (empty or non-directory
//     returns an error, even if places.System == nil), resolved through
//     symlinks, and is the ONLY directory searched.
//   - Otherwise, for this machine's system, checks checkout/release,
//     checkout/debug, then installed/pi-env-<platform>-<arch>/<file>.
//   - For any other system, checks only installed/pi-env-<platform>-<arch>/<file>.
//   - A daemon must be a regular file reached through valid links.
func DaemonsOf(places DaemonPlaces) (*PiEnvDaemons, error) {
	var directory string
	hasNamed := false
	if places.Named != nil {
		dir, err := namedDaemonDirectory(*places.Named)
		if err != nil {
			return nil, err
		}
		directory = dir
		hasNamed = true
	}

	of := func(wanted System) string {
		if hasNamed {
			cand := daemonInDirectory(directory, wanted)
			if isRegularFile(cand) {
				return cand
			}
			return ""
		}
		file := daemonFileName(wanted)
		built := places.Checkout != "" && places.System != nil && *places.System == wanted
		candidates := make([]string, 0, 3)
		if built {
			candidates = append(candidates,
				filepath.Join(places.Checkout, "release", file),
				filepath.Join(places.Checkout, "debug", file),
			)
		}
		if places.Installed != "" {
			candidates = append(candidates, daemonInDirectory(places.Installed, wanted))
		}
		for _, cand := range candidates {
			if isRegularFile(cand) {
				return cand
			}
		}
		return ""
	}

	var local string
	if places.System != nil {
		local = of(*places.System)
	}
	return &PiEnvDaemons{
		Local: local,
		forFn: of,
	}, nil
}

func namedDaemonDirectory(named string) (string, error) {
	if named == "" {
		return "", fmt.Errorf(`pig-roam: %s names no directory: "%s"`, PiEnvDaemonsEnv, named)
	}
	info, err := os.Stat(named)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf(`pig-roam: %s names no directory: "%s"`, PiEnvDaemonsEnv, named)
	}
	real, err := filepath.EvalSymlinks(named)
	if err != nil {
		return "", fmt.Errorf(`pig-roam: %s names no directory: "%s"`, PiEnvDaemonsEnv, named)
	}
	return real, nil
}

func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func daemonInDirectory(directory string, system System) string {
	return filepath.Join(directory, fmt.Sprintf("pi-env-%s-%s", system.Platform, system.Arch), daemonFileName(system))
}

func daemonFileName(system System) string {
	if system.Platform == "windows" {
		return "pi-env.exe"
	}
	return "pi-env"
}
