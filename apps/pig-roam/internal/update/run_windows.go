// SPDX-License-Identifier: MIT

package update

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"

	pigroam "github.com/Pi-in-Go/PiG/apps/pig-roam"
)

// alone holds folder for one update at a time, whichever program runs it. Windows deletes the file with its last handle, so
// it ends with the program.
func alone(folder string) (release func(), err error) {
	name, err := windows.UTF16PtrFromString(filepath.Join(folder, ".pig-roam.update.lock"))
	if err != nil {
		return nil, err
	}
	lock, err := windows.CreateFile(name, windows.GENERIC_WRITE|windows.DELETE, 0, nil, windows.OPEN_ALWAYS, windows.FILE_FLAG_DELETE_ON_CLOSE, 0)
	if errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return nil, errors.New("another update is running")
	}
	if err != nil {
		return nil, err
	}
	return func() { _ = windows.CloseHandle(lock) }, nil
}

// installer is the command that runs the installer, without a window of its own.
func installer(ctx context.Context) (cmd *exec.Cmd, done func(), err error) {
	dir, err := os.MkdirTemp("", "pig-roam-update-")
	if err != nil {
		return nil, nil, err
	}
	done = func() { _ = os.RemoveAll(dir) }
	script := filepath.Join(dir, "install.ps1")
	if err := os.WriteFile(script, []byte(pigroam.Installer), 0o600); err != nil {
		done()
		return nil, nil, err
	}
	cmd = exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", script)
	// Windows PowerShell does not find its own modules with the module path of a PowerShell 7 that started PiG Roam.
	cmd.Env = slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(strings.ToUpper(v), "PSMODULEPATH=") })
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	return cmd, done, nil
}

// Tidy removes the programs an update replaced while they ran. One that still runs stays until the next time.
func Tidy() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	here := filepath.Dir(exe)
	if _, err := os.Stat(filepath.Join(here, uninstaller)); err != nil {
		return
	}
	old, _ := filepath.Glob(filepath.Join(here, "*.old"))
	for _, path := range old {
		_ = os.Remove(path)
	}
}
