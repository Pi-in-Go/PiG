//go:build windows

package ssh

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
)

const askpassPowerShellHelper = `
$addr = $env:P4_SSH_ASKPASS_SOCKET
$id = $env:P4_SSH_ASKPASS_ID
$parts = $addr.Split(':')
$client = New-Object System.Net.Sockets.TcpClient($parts[0], [int]$parts[1])
try {
    $stream = $client.GetStream()
    $bytes = [System.Text.Encoding]::UTF8.GetBytes($id + "` + "`n" + `")
    $stream.Write($bytes, 0, $bytes.Length)
    $client.Client.Shutdown([System.Net.Sockets.SocketShutdown]::Send)
    $ms = New-Object System.IO.MemoryStream
    $stream.CopyTo($ms)
    $ans = $ms.ToArray()
    if ($ans.Length -eq 0) { exit 1 }
    [Console]::OpenStandardOutput().Write($ans, 0, $ans.Length)
    [Console]::Write("` + "`n" + `")
} finally {
    $client.Close()
}
`

func listenAskpassSocket(_ string) (net.Listener, string, string, string, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, "", "", "", err
	}
	return l, "tcp", l.Addr().String(), "", nil
}

func writeAskpassHelper(dir, _ string, opts AskpassOptions) (string, error) {
	helper := filepath.Join(dir, "askpass.cmd")
	if opts.HelperExec != "" {
		escaped := strings.ReplaceAll(opts.HelperExec, `"`, `""`)
		script := fmt.Sprintf("@echo off\r\n\"%s\" %%*\r\n", escaped)
		if err := os.WriteFile(helper, []byte(script), 0o700); err != nil {
			return "", err
		}
		return helper, nil
	}
	ps := filepath.Join(dir, "askpass.ps1")
	if err := os.WriteFile(ps, []byte(askpassPowerShellHelper), 0o600); err != nil {
		return "", err
	}
	script := fmt.Sprintf("@echo off\r\npowershell -NoProfile -NonInteractive -ExecutionPolicy Bypass -File \"%s\" %%*\r\n", ps)
	if err := os.WriteFile(helper, []byte(script), 0o700); err != nil {
		return "", err
	}
	return helper, nil
}
