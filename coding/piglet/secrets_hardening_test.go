package piglet

import (
	"bytes"
	"context"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/internal/testenv"
)

func TestResolvedSecretsNilReceiverGuards(t *testing.T) {
	var nilSecrets *ResolvedSecrets

	env, err := nilSecrets.RuntimeEnvironment()
	if err != nil {
		t.Fatalf("nil RuntimeEnvironment error = %v", err)
	}
	if len(env) != 0 {
		t.Fatalf("nil RuntimeEnvironment = %#v, want empty", env)
	}

	agentEnv, err := nilSecrets.AgentEnvironment(nil)
	if err != nil {
		t.Fatalf("nil AgentEnvironment(nil) error = %v", err)
	}
	if len(agentEnv) != 0 {
		t.Fatalf("nil AgentEnvironment(nil) = %#v, want empty", agentEnv)
	}

	p, err := ParseBytes([]byte("name: need-secret\nsecrets:\n  - name: tok\n    from: {env: TOK}\nagentEnv:\n  image: dev:1\n  secrets:\n    - secretRef: tok\n      target: {env: TOK}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := nilSecrets.AgentEnvironment(p); err == nil || !strings.Contains(err.Error(), "was not resolved") {
		t.Fatalf("nil AgentEnvironment(with binding) error = %v, want not resolved", err)
	}
}

func TestResolveSecretFileHardening(t *testing.T) {
	t.Run("oversized file rejected", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "big-secret")
		writeOwnerOnlySecret(t, file, bytes.Repeat([]byte("a"), maxSecretFileBytes+1))
		p, err := ParseBytes([]byte("name: big\nsecrets:\n  - name: tok\n    from: {file: " + file + "}\nagentEnv:\n  image: dev:1\n  secrets:\n    - secretRef: tok\n      target: {env: TOK}\n"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ResolveRequiredSecrets(context.Background(), p); err == nil || !strings.Contains(err.Error(), "no larger than") {
			t.Fatalf("oversized secret error = %v, want size rejection", err)
		}
	})

	if runtime.GOOS != "windows" {
		t.Run("symlink rejected", func(t *testing.T) {
			dir := t.TempDir()
			target := filepath.Join(dir, "real-secret")
			writeOwnerOnlySecret(t, target, []byte("SECRET\n"))
			link := filepath.Join(dir, "link-secret")
			testenv.Symlink(t, target, link)
			p, err := ParseBytes([]byte("name: sym\nsecrets:\n  - name: tok\n    from: {file: " + link + "}\nagentEnv:\n  image: dev:1\n  secrets:\n    - secretRef: tok\n      target: {env: TOK}\n"))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ResolveRequiredSecrets(context.Background(), p); err == nil || !strings.Contains(err.Error(), "regular file") {
				t.Fatalf("symlink secret error = %v, want regular file rejection", err)
			}
		})
	}
}
