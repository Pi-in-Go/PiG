//go:build !windows

package ssh

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
)

const askpassNodeHelper = `
const { connect } = require("node:net");
const socket = connect(process.env.P4_SSH_ASKPASS_SOCKET);
const chunks = [];
socket.on("data", (chunk) => chunks.push(chunk));
socket.on("error", () => process.exit(1));
socket.on("end", () => {
	const answer = Buffer.concat(chunks);
	if (answer.length === 0) process.exit(1);
	process.stdout.write(answer);
	process.stdout.write("\n");
});
socket.end(process.env.P4_SSH_ASKPASS_ID + "\n");
`

const askpassPythonHelper = `
import os, socket, sys
s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
try:
    s.connect(os.environ["P4_SSH_ASKPASS_SOCKET"])
    s.sendall((os.environ["P4_SSH_ASKPASS_ID"] + "\n").encode("utf-8"))
    s.shutdown(socket.SHUT_WR)
    chunks = []
    while True:
        data = s.recv(4096)
        if not data:
            break
        chunks.append(data)
    answer = b"".join(chunks)
    if not answer:
        sys.exit(1)
    sys.stdout.buffer.write(answer + b"\n")
except Exception:
    sys.exit(1)
finally:
    s.close()
`

func listenAskpassSocket(dir string) (net.Listener, string, string, string, error) {
	socketPath := filepath.Join(dir, "askpass.sock")
	cleanupDir := ""
	// Unix sockaddr_un.sun_path is limited to ~104 bytes on macOS / ~108 bytes on Linux.
	if len(socketPath) >= 96 {
		shortDir, err := os.MkdirTemp("", "p4-ap-*")
		if err != nil {
			return nil, "", "", "", err
		}
		if err := os.Chmod(shortDir, 0o700); err != nil {
			_ = os.RemoveAll(shortDir)
			return nil, "", "", "", err
		}
		cleanupDir = shortDir
		socketPath = filepath.Join(shortDir, "a.sock")
	}
	_ = os.Remove(socketPath)
	l, err := net.Listen("unix", socketPath)
	if err != nil {
		if cleanupDir != "" {
			_ = os.RemoveAll(cleanupDir)
		}
		return nil, "", "", "", err
	}
	if err := os.Chmod(socketPath, 0o600); err != nil {
		_ = l.Close()
		if cleanupDir != "" {
			_ = os.RemoveAll(cleanupDir)
		}
		return nil, "", "", "", err
	}
	return l, "unix", socketPath, cleanupDir, nil
}

func writeAskpassHelper(dir, _ string, opts AskpassOptions) (string, error) {
	helper := filepath.Join(dir, "askpass")
	if opts.HelperExec != "" {
		script := fmt.Sprintf("#!/bin/sh\nexec %s \"$@\"\n", posixQuote(opts.HelperExec))
		if err := os.WriteFile(helper, []byte(script), 0o700); err != nil {
			return "", err
		}
		return helper, os.Chmod(helper, 0o700)
	}

	// Prefer explicit NodePath (supports paths containing spaces like Application Support).
	if opts.NodePath != "" {
		return writeNodeAskpassHelper(dir, helper, opts.NodePath)
	}
	if pyPath, err := exec.LookPath("python3"); err == nil {
		code := filepath.Join(dir, "askpass.py")
		if err := os.WriteFile(code, []byte(askpassPythonHelper), 0o600); err != nil {
			return "", err
		}
		script := fmt.Sprintf("#!/bin/sh\nexec %s %s \"$@\"\n", posixQuote(pyPath), posixQuote(code))
		if err := os.WriteFile(helper, []byte(script), 0o700); err != nil {
			return "", err
		}
		return helper, os.Chmod(helper, 0o700)
	}
	if nodePath, err := exec.LookPath("node"); err == nil {
		return writeNodeAskpassHelper(dir, helper, nodePath)
	}
	return "", fmt.Errorf("no python3 or node runtime found for SSH_ASKPASS helper")
}

func writeNodeAskpassHelper(dir, helper, nodePath string) (string, error) {
	code := filepath.Join(dir, "askpass.js")
	if err := os.WriteFile(code, []byte(askpassNodeHelper), 0o600); err != nil {
		return "", err
	}
	script := fmt.Sprintf("#!/bin/sh\nexec %s %s \"$@\"\n", posixQuote(nodePath), posixQuote(code))
	if err := os.WriteFile(helper, []byte(script), 0o700); err != nil {
		return "", err
	}
	return helper, os.Chmod(helper, 0o700)
}
