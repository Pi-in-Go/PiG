package env

// Ports packages/env/src/paths.ts

import "github.com/Pi-in-Go/PiG/internal/nodepath"

// PiFolders is the family folder of Pi's tools for each kind of file, in the platform's own spelling.
type PiFolders struct {
	// Config is what a person writes and may share between machines.
	Config string
	// Data is the machine's own data.
	Data string
	// State is logs and other state worth keeping but not backing up.
	State string
	// Cache is what can be made again.
	Cache string
}

// EnvPaths is pi-env's folders, and the other folders found through it, in the platform's own spelling.
type EnvPaths struct {
	// Data is the enrollment, the credentials, the port forwards and the installed binary.
	Data string
	// State is the agent's log and the status it reports.
	State string
	// Tools is the pi-env binaries a deployment over SSH puts there.
	Tools string
	// Uploads is Pi Roam's uploads: the files people attach and the agents make, one folder per session (or workspace)
	// working on the machine, whichever Pi it belongs to.
	Uploads string
}

// PiFoldersOn returns the family folders on platform (Node's names: "darwin", "win32", "linux", "android", etc.) for
// the user whose home is home, the environment being env: Apple's folders on macOS, which reads no variable, and its
// config in `~/.config/pi`; on Windows the config in `<home>\.config\pi` too and the rest in `%LOCALAPPDATA%\Pi` (its
// state in `logs` and its cache in `cache` below it); the XDG base directories elsewhere. A variable counts only when
// it is an absolute path; paths are joined with the platform's separator, whatever the host's.
func PiFoldersOn(platform string, env map[string]string, home string) PiFolders {
	if platform == "darwin" {
		library := nodepath.PosixJoin(home, "Library")
		return PiFolders{
			Config: nodepath.PosixJoin(home, ".config", "pi"),
			Data:   nodepath.PosixJoin(library, "Application Support", "Pi"),
			State:  nodepath.PosixJoin(library, "Logs", "Pi"),
			Cache:  nodepath.PosixJoin(library, "Caches", "Pi"),
		}
	}
	if platform == "win32" {
		local := nodepath.Win32Join(absoluteOrWin32(env["LOCALAPPDATA"], nodepath.Win32Join(home, "AppData", "Local")), "Pi")
		return PiFolders{
			Config: nodepath.Win32Join(home, ".config", "pi"),
			Data:   local,
			State:  nodepath.Win32Join(local, "logs"),
			Cache:  nodepath.Win32Join(local, "cache"),
		}
	}
	base := func(variable, fallback string) string {
		return nodepath.PosixJoin(absoluteOrPosix(variable, nodepath.PosixJoin(home, fallback)), "pi")
	}
	return PiFolders{
		Config: base(env["XDG_CONFIG_HOME"], ".config"),
		Data:   base(env["XDG_DATA_HOME"], ".local/share"),
		State:  base(env["XDG_STATE_HOME"], ".local/state"),
		Cache:  base(env["XDG_CACHE_HOME"], ".cache"),
	}
}

// EnvPathsOn returns pi-env's folders on platform (PiFoldersOn): `env`, `tools` and `uploads`, lower case on every
// system. On Linux and Android no `XDG_*` variable counts: pi-env's files are found from every shell, service manager
// and `ssh` command, whose variables differ, so they are where the defaults put them (docs/paths.md).
func EnvPathsOn(platform string, env map[string]string, home string) EnvPaths {
	var usedEnv map[string]string
	if platform == "win32" {
		usedEnv = env
	}
	folders := PiFoldersOn(platform, usedEnv, home)
	join := nodepath.PosixJoin
	if platform == "win32" {
		join = nodepath.Win32Join
	}
	return EnvPaths{
		Data:    join(folders.Data, "env"),
		State:   join(folders.State, "env"),
		Tools:   join(folders.Data, "tools"),
		Uploads: join(folders.Data, "uploads"),
	}
}

// RemoteToolsDir returns the Tools folder on the remote system remote (DetectPlatform), where DeployDaemon puts
// `pi-env-<hash>`: from its home and, on Windows, the `LOCALAPPDATA` its probe reported.
func RemoteToolsDir(remote RemotePlatform) string {
	platform := remote.Platform
	if platform == "windows" {
		platform = "win32"
	}
	var env map[string]string
	if remote.DataHome != "" {
		env = map[string]string{"LOCALAPPDATA": remote.DataHome}
	}
	return EnvPathsOn(platform, env, remote.Home).Tools
}

// RemoteUploadsDir returns the uploads folder on the machine whose daemon answered info (`hello`): from its system, its
// home and, on Windows, the `LOCALAPPDATA` it reported.
func RemoteUploadsDir(info RemoteInfo) string {
	platform := "linux"
	switch info.OS {
	case "macos":
		platform = "darwin"
	case "windows":
		platform = "win32"
	}
	var env map[string]string
	if info.DataHome != "" {
		env = map[string]string{"LOCALAPPDATA": info.DataHome}
	}
	return EnvPathsOn(platform, env, info.Home).Uploads
}

func absoluteOrPosix(value, fallback string) string {
	if value != "" && nodepath.PosixIsAbsolute(value) {
		return value
	}
	return fallback
}

func absoluteOrWin32(value, fallback string) string {
	if value != "" && nodepath.Win32IsAbsolute(value) {
		return value
	}
	return fallback
}
