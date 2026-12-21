package shellenv

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"unicode/utf16"
)

// HelperHandlers receives output chunks and the single completion code from a long-running helper.
// Upstream: apps/p4/plugins/shell-env/registry-watch.ts:11.
type HelperHandlers struct {
	Output func(chunk []byte)
	End    func(code string)
}

// RunHelper starts a long-running helper process until Stop() is called.
// Upstream: apps/p4/plugins/shell-env/registry-watch.ts:18-23.
type RunHelper func(ctx context.Context, file string, args []string, env map[string]string, handlers HelperHandlers) RegistryWatch

// RegistryHandlers receives line notifications and end notification from a registry watch.
// Upstream: apps/p4/plugins/shell-env/registry-watch.ts:26.
type RegistryHandlers struct {
	Line func()
	End  func(code string)
}

// RegistryWatch represents a running registry watch that can be stopped.
// Upstream: apps/p4/plugins/shell-env/registry-watch.ts:29.
type RegistryWatch interface {
	Stop()
}

// RegistryWatchCommandSpec describes the PowerShell command and arguments for Windows registry watching.
type RegistryWatchCommandSpec struct {
	File string
	Args []string
}

// RegistryWatchScript is the PowerShell helper script waiting on RegNotifyChangeKeyValue
// for HKCU\Environment and HKLM\...\Environment and exiting when parent exits.
// Upstream: apps/p4/plugins/shell-env/registry-watch.ts:37-59.
const RegistryWatchScript = `$ErrorActionPreference = 'Stop'
Add-Type -Namespace PiShellEnv -Name Native -MemberDefinition '[DllImport("advapi32.dll")] public static extern int RegNotifyChangeKeyValue(Microsoft.Win32.SafeHandles.SafeRegistryHandle key, bool watchSubtree, int notifyFilter, Microsoft.Win32.SafeHandles.SafeWaitHandle notifyEvent, bool asynchronous);'
$keys = @(
  [Microsoft.Win32.Registry]::CurrentUser.OpenSubKey('Environment'),
  [Microsoft.Win32.Registry]::LocalMachine.OpenSubKey('SYSTEM\CurrentControlSet\Control\Session Manager\Environment')
)
$changed = @($keys | ForEach-Object { New-Object System.Threading.AutoResetEvent -ArgumentList $false })
$server = [System.Diagnostics.Process]::GetProcessById([int]$env:PI_SHELL_ENV_PARENT)
$serverEnded = New-Object System.Threading.ManualResetEvent -ArgumentList $false
$serverEnded.SafeWaitHandle = New-Object Microsoft.Win32.SafeHandles.SafeWaitHandle -ArgumentList $server.Handle, $false
function Arm([int]$at) {
  if ([PiShellEnv.Native]::RegNotifyChangeKeyValue($keys[$at].Handle, $false, 4, $changed[$at].SafeWaitHandle, $true) -ne 0) { exit 3 }
}
Arm 0
Arm 1
[Console]::Out.WriteLine('ready')
while ($true) {
  $at = [System.Threading.WaitHandle]::WaitAny([System.Threading.WaitHandle[]]@($changed[0], $changed[1], $serverEnded))
  if ($at -eq 2) { exit 0 }
  Arm $at
  [Console]::Out.WriteLine('changed')
}
`

// RegistryWatchCommand returns the PowerShell invocation with UTF-16LE base64-encoded script.
// Upstream: apps/p4/plugins/shell-env/registry-watch.ts:62-70.
func RegistryWatchCommand() RegistryWatchCommandSpec {
	return RegistryWatchCommandSpec{
		File: "powershell.exe",
		Args: []string{
			"-NoProfile",
			"-NonInteractive",
			"-EncodedCommand",
			encodeUTF16LEBase64(RegistryWatchScript),
		},
	}
}

func encodeUTF16LEBase64(s string) string {
	u := utf16.Encode([]rune(s))
	b := make([]byte, len(u)*2)
	for i, code := range u {
		b[i*2] = byte(code)
		b[i*2+1] = byte(code >> 8)
	}
	return base64.StdEncoding.EncodeToString(b)
}

type registryWatchHandle struct {
	stopFn func()
}

func (h *registryWatchHandle) Stop() {
	if h != nil && h.stopFn != nil {
		h.stopFn()
	}
}

// StartRegistryWatch starts the Windows registry watch helper and decodes non-empty lines.
// Upstream: apps/p4/plugins/shell-env/registry-watch.ts:76-106.
func StartRegistryWatch(
	ctx context.Context,
	run RunHelper,
	env map[string]string,
	parentPID int,
	handlers RegistryHandlers,
) RegistryWatch {
	cmdSpec := RegistryWatchCommand()
	childEnv := copyEnvSanitized(env)
	childEnv["PI_SHELL_ENV_PARENT"] = strconv.Itoa(parentPID)

	var mu sync.Mutex
	pending := ""
	stopped := false

	helper := run(ctx, cmdSpec.File, cmdSpec.Args, childEnv, HelperHandlers{
		Output: func(chunk []byte) {
			mu.Lock()
			if stopped {
				mu.Unlock()
				return
			}
			combined := pending + string(chunk)
			lines := strings.Split(combined, "\n")
			pending = lines[len(lines)-1]
			lines = lines[:len(lines)-1]
			mu.Unlock()

			for _, line := range lines {
				if strings.TrimSpace(line) != "" && handlers.Line != nil {
					handlers.Line()
				}
			}
		},
		End: func(code string) {
			mu.Lock()
			isStopped := stopped
			mu.Unlock()
			if !isStopped && handlers.End != nil {
				handlers.End(code)
			}
		},
	})

	return &registryWatchHandle{
		stopFn: func() {
			mu.Lock()
			stopped = true
			mu.Unlock()
			if helper != nil {
				helper.Stop()
			}
		},
	}
}

// RunHelperOS runs a helper subprocess until stopped or context cancelled.
// Upstream: apps/p4/plugins/shell-env/registry-watch.ts:109-128.
func RunHelperOS(ctx context.Context, file string, args []string, env map[string]string, handlers HelperHandlers) RegistryWatch {
	cleanFile, cleanArgs, cleanEnv, _, err := sanitizeExecInputs(file, args, env, "")
	if err != nil {
		go func() {
			if handlers.End != nil {
				handlers.End("EINVAL")
			}
		}()
		return &registryWatchHandle{stopFn: func() {}}
	}

	cmd := exec.Command(cleanFile, cleanArgs...)
	cmd.Env = cleanEnv
	cmd.Stdin = nil
	cmd.Stderr = io.Discard

	stdout, pipeErr := cmd.StdoutPipe()
	if pipeErr != nil {
		go func() {
			if handlers.End != nil {
				handlers.End(errnoCodeFromError(pipeErr))
			}
		}()
		return &registryWatchHandle{stopFn: func() {}}
	}

	var mu sync.Mutex
	ended := false
	finish := func(code string) {
		mu.Lock()
		if ended {
			mu.Unlock()
			return
		}
		ended = true
		mu.Unlock()
		if handlers.End != nil {
			handlers.End(code)
		}
	}

	if err := cmd.Start(); err != nil {
		code := errnoCodeFromError(err)
		go finish(code)
		return &registryWatchHandle{stopFn: func() {}}
	}

	done := make(chan struct{})
	stopFn := func() {
		mu.Lock()
		already := ended
		ended = true
		mu.Unlock()
		if !already && cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		<-done
	}

	go func() {
		defer close(done)
		stopWatch := context.AfterFunc(ctx, func() {
			mu.Lock()
			already := ended
			mu.Unlock()
			if !already && cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
		})
		defer stopWatch()

		buf := make([]byte, 4096)
		for {
			n, rerr := stdout.Read(buf)
			if n > 0 {
				mu.Lock()
				isEnded := ended
				mu.Unlock()
				if !isEnded && handlers.Output != nil {
					chunk := make([]byte, n)
					copy(chunk, buf[:n])
					handlers.Output(chunk)
				}
			}
			if rerr != nil {
				break
			}
		}

		waitErr := cmd.Wait()
		if waitErr == nil {
			finish("exit 0")
			return
		}
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			if code := exitErr.ExitCode(); code >= 0 {
				finish(fmt.Sprintf("exit %d", code))
				return
			}
			finish("SIGKILL")
			return
		}
		finish(errnoCodeFromError(waitErr))
	}()

	return &registryWatchHandle{stopFn: stopFn}
}
