// SPDX-License-Identifier: MIT
//go:build !windows

package ssh

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A ProxyCommand can outlive a killed ssh and keep its stderr open.
func TestSSHRunEndsWithItsContextDespiteAProxyCommand(t *testing.T) {
	fake := filepath.Join(t.TempDir(), "ssh")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nsleep 12 &\nexec sleep 12\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	err := sshRun(ctx, PiEnvTarget{Host: "h", KnownHostsFile: "/dev/null", HostKeyAlias: "h", SSH: fake}, "true")
	if err == nil {
		t.Fatal("a cancelled connection succeeded")
	}
	if took := time.Since(start); took > 6*time.Second {
		t.Fatalf("returned after %s (%v): it waited for the proxy", took, err)
	}
}
