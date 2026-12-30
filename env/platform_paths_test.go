package env

import (
	"strings"
	"testing"
)

func TestPlatformPathsFixtureCases(t *testing.T) {
	t.Parallel()
	type caseSpec struct {
		name     string
		platform string
		home     string
		env      map[string]string
		pi       PiFolders
		envPaths EnvPaths
	}
	cases := []caseSpec{
		{
			name:     "macOS: Apple's folders, no variable read",
			platform: "darwin",
			home:     "/Users/ada",
			env: map[string]string{
				"XDG_CONFIG_HOME": "/elsewhere/config",
				"XDG_DATA_HOME":   "/elsewhere/share",
				"XDG_STATE_HOME":  "/elsewhere/state",
				"XDG_CACHE_HOME":  "/elsewhere/cache",
			},
			pi: PiFolders{
				Config: "/Users/ada/.config/pi/server/work",
				Data:   "/Users/ada/Library/Application Support/Pi/pis/work",
				State:  "/Users/ada/Library/Logs/Pi/pis/work",
				Cache:  "/Users/ada/Library/Caches/Pi/pis/work",
			},
			envPaths: EnvPaths{
				Data:    "/Users/ada/Library/Application Support/Pi/env",
				State:   "/Users/ada/Library/Logs/Pi/env",
				Tools:   "/Users/ada/Library/Application Support/Pi/tools",
				Uploads: "/Users/ada/Library/Application Support/Pi/uploads",
			},
		},
		{
			name:     "Linux: the XDG defaults",
			platform: "linux",
			home:     "/home/ada",
			env:      map[string]string{},
			pi: PiFolders{
				Config: "/home/ada/.config/pi/server/default",
				Data:   "/home/ada/.local/share/pi/pis/default",
				State:  "/home/ada/.local/state/pi/pis/default",
				Cache:  "/home/ada/.cache/pi/pis/default",
			},
			envPaths: EnvPaths{
				Data:    "/home/ada/.local/share/pi/env",
				State:   "/home/ada/.local/state/pi/env",
				Tools:   "/home/ada/.local/share/pi/tools",
				Uploads: "/home/ada/.local/share/pi/uploads",
			},
		},
		{
			name:     "Linux: absolute XDG variables move a Pi's kinds; pi-env follows none",
			platform: "linux",
			home:     "/home/ada",
			env: map[string]string{
				"XDG_CONFIG_HOME": "/srv/ada/config",
				"XDG_DATA_HOME":   "/srv/ada/share",
				"XDG_STATE_HOME":  "/srv/ada/state",
				"XDG_CACHE_HOME":  "/srv/ada/cache",
			},
			pi: PiFolders{
				Config: "/srv/ada/config/pi/server/work",
				Data:   "/srv/ada/share/pi/pis/work",
				State:  "/srv/ada/state/pi/pis/work",
				Cache:  "/srv/ada/cache/pi/pis/work",
			},
			envPaths: EnvPaths{
				Data:    "/home/ada/.local/share/pi/env",
				State:   "/home/ada/.local/state/pi/env",
				Tools:   "/home/ada/.local/share/pi/tools",
				Uploads: "/home/ada/.local/share/pi/uploads",
			},
		},
		{
			name:     "Linux: relative and empty XDG variables are ignored",
			platform: "linux",
			home:     "/home/ada",
			env: map[string]string{
				"XDG_CONFIG_HOME": "config",
				"XDG_DATA_HOME":   "",
				"XDG_STATE_HOME":  "./state",
				"XDG_CACHE_HOME":  "~/cache",
			},
			pi: PiFolders{
				Config: "/home/ada/.config/pi/server/default",
				Data:   "/home/ada/.local/share/pi/pis/default",
				State:  "/home/ada/.local/state/pi/pis/default",
				Cache:  "/home/ada/.cache/pi/pis/default",
			},
			envPaths: EnvPaths{
				Data:    "/home/ada/.local/share/pi/env",
				State:   "/home/ada/.local/state/pi/env",
				Tools:   "/home/ada/.local/share/pi/tools",
				Uploads: "/home/ada/.local/share/pi/uploads",
			},
		},
		{
			name:     "Android: as Linux",
			platform: "android",
			home:     "/data/data/com.termux/files/home",
			env:      map[string]string{"XDG_DATA_HOME": "/data/data/com.termux/files/usr/share"},
			pi: PiFolders{
				Config: "/data/data/com.termux/files/home/.config/pi/server/default",
				Data:   "/data/data/com.termux/files/usr/share/pi/pis/default",
				State:  "/data/data/com.termux/files/home/.local/state/pi/pis/default",
				Cache:  "/data/data/com.termux/files/home/.cache/pi/pis/default",
			},
			envPaths: EnvPaths{
				Data:    "/data/data/com.termux/files/home/.local/share/pi/env",
				State:   "/data/data/com.termux/files/home/.local/state/pi/env",
				Tools:   "/data/data/com.termux/files/home/.local/share/pi/tools",
				Uploads: "/data/data/com.termux/files/home/.local/share/pi/uploads",
			},
		},
		{
			name:     "Windows: LOCALAPPDATA holds data, state and cache; the config is in the home",
			platform: "win32",
			home:     `C:\Users\ada`,
			env: map[string]string{
				"APPDATA":       `D:\Profiles\ada\Roaming`,
				"LOCALAPPDATA":  `D:\Profiles\ada\Local`,
				"XDG_DATA_HOME": `C:\elsewhere`,
			},
			pi: PiFolders{
				Config: `C:\Users\ada\.config\pi\server\work`,
				Data:   `D:\Profiles\ada\Local\Pi\pis\work`,
				State:  `D:\Profiles\ada\Local\Pi\logs\pis\work`,
				Cache:  `D:\Profiles\ada\Local\Pi\cache\pis\work`,
			},
			envPaths: EnvPaths{
				Data:    `D:\Profiles\ada\Local\Pi\env`,
				State:   `D:\Profiles\ada\Local\Pi\logs\env`,
				Tools:   `D:\Profiles\ada\Local\Pi\tools`,
				Uploads: `D:\Profiles\ada\Local\Pi\uploads`,
			},
		},
		{
			name:     "Windows: without the variables, their defaults under the home",
			platform: "win32",
			home:     `C:\Users\ada`,
			env:      map[string]string{"LOCALAPPDATA": "Local"},
			pi: PiFolders{
				Config: `C:\Users\ada\.config\pi\server\default`,
				Data:   `C:\Users\ada\AppData\Local\Pi\pis\default`,
				State:  `C:\Users\ada\AppData\Local\Pi\logs\pis\default`,
				Cache:  `C:\Users\ada\AppData\Local\Pi\cache\pis\default`,
			},
			envPaths: EnvPaths{
				Data:    `C:\Users\ada\AppData\Local\Pi\env`,
				State:   `C:\Users\ada\AppData\Local\Pi\logs\env`,
				Tools:   `C:\Users\ada\AppData\Local\Pi\tools`,
				Uploads: `C:\Users\ada\AppData\Local\Pi\uploads`,
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			gotEnv := EnvPathsOn(tc.platform, tc.env, tc.home)
			if gotEnv != tc.envPaths {
				t.Errorf("EnvPathsOn = %+v, want %+v", gotEnv, tc.envPaths)
			}
			folders := PiFoldersOn(tc.platform, tc.env, tc.home)
			sep := "/"
			if tc.platform == "win32" {
				sep = `\`
			}
			checkKind := func(kind, base, full string) {
				if !strings.HasPrefix(full, base) {
					t.Errorf("PiFoldersOn.%s = %q is not a prefix of %q", kind, base, full)
					return
				}
				if parts := strings.Split(full[len(base):], sep); len(parts) != 3 {
					t.Errorf("PiFoldersOn.%s suffix %q has %d parts, want 3", kind, full[len(base):], len(parts))
				}
			}
			checkKind("Config", folders.Config, tc.pi.Config)
			checkKind("Data", folders.Data, tc.pi.Data)
			checkKind("State", folders.State, tc.pi.State)
			checkKind("Cache", folders.Cache, tc.pi.Cache)
		})
	}
}

func TestRemoteToolsDir(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		remote RemotePlatform
		want   string
	}{
		{"macOS", RemotePlatform{Platform: "darwin", Home: "/Users/ada"}, "/Users/ada/Library/Application Support/Pi/tools"},
		{"Linux", RemotePlatform{Platform: "linux", Home: "/home/ada"}, "/home/ada/.local/share/pi/tools"},
		{"Android", RemotePlatform{Platform: "android", Home: "/h"}, "/h/.local/share/pi/tools"},
		{"Windows", RemotePlatform{Platform: "windows", Home: `C:\Users\ada`}, `C:\Users\ada\AppData\Local\Pi\tools`},
		{"Windows, LOCALAPPDATA", RemotePlatform{Platform: "windows", Home: `C:\Users\ada`, DataHome: `D:\Local`}, `D:\Local\Pi\tools`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := RemoteToolsDir(tc.remote); got != tc.want {
				t.Errorf("RemoteToolsDir(%+v) = %q, want %q", tc.remote, got, tc.want)
			}
		})
	}
}

func TestRemoteUploadsDir(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		info RemoteInfo
		want string
	}{
		{"macOS", RemoteInfo{OS: "macos", Home: "/Users/ada"}, "/Users/ada/Library/Application Support/Pi/uploads"},
		{"Linux", RemoteInfo{OS: "linux", Home: "/home/ada"}, "/home/ada/.local/share/pi/uploads"},
		{"Android", RemoteInfo{OS: "android", Home: "/h"}, "/h/.local/share/pi/uploads"},
		{"Windows", RemoteInfo{OS: "windows", Home: `C:\Users\ada`}, `C:\Users\ada\AppData\Local\Pi\uploads`},
		{"Windows, LOCALAPPDATA", RemoteInfo{OS: "windows", Home: `C:\Users\ada`, DataHome: `D:\Local`}, `D:\Local\Pi\uploads`},
		{"Windows, LOCALAPPDATA not absolute", RemoteInfo{OS: "windows", Home: `C:\Users\ada`, DataHome: "Local"}, `C:\Users\ada\AppData\Local\Pi\uploads`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := RemoteUploadsDir(tc.info); got != tc.want {
				t.Errorf("RemoteUploadsDir(%+v) = %q, want %q", tc.info, got, tc.want)
			}
		})
	}
}
