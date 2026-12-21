package ssh

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func effectiveSSHOptions(t *testing.T, args []string) map[string][]string {
	t.Helper()
	cmd := exec.Command("ssh", append([]string{"-G"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("ssh -G failed: %v: %s", err, out)
	}
	opts := make(map[string][]string)
	for _, line := range strings.Split(string(out), "\n") {
		if line == "" {
			continue
		}
		k, v, ok := strings.Cut(line, " ")
		if !ok {
			continue
		}
		opts[k] = append(opts[k], strings.TrimSpace(v))
	}
	return opts
}

func TestRouteIsolationAndProxyRefusal(t *testing.T) {
	if _, err := exec.LookPath("ssh"); err != nil {
		t.Skip("ssh not available")
	}
	ctx := context.Background()
	dir := t.TempDir()

	writeUserCfg := func(lines ...string) string {
		p := filepath.Join(dir, "config")
		body := "Host box\n"
		for _, l := range lines {
			body += "  " + l + "\n"
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatalf("write config: %v", err)
		}
		return p
	}

	// 1. Keeps HostName, Port, User and strips IdentityFile & CertificateFile.
	cfg := writeUserCfg(
		"HostName box.internal",
		"Port 2200",
		"IdentityFile /tmp/server_user_key",
		"CertificateFile /tmp/server_user_cert",
	)
	routePath := filepath.Join(dir, "route-key")
	if err := WriteRoute(ctx, routePath, SSHAddress{Host: "box", User: "anna"}, RouteAuthKey, cfg); err != nil {
		t.Fatalf("WriteRoute key: %v", err)
	}
	rawRoute, err := os.ReadFile(routePath)
	if err != nil {
		t.Fatalf("read route: %v", err)
	}
	if strings.Contains(string(rawRoute), "Identity") || strings.Contains(string(rawRoute), "Certificate") {
		t.Fatalf("route file leaked credentials:\n%s", rawRoute)
	}

	args, err := SSHArguments(PiEnvTarget{
		Host:           "box",
		User:           "anna",
		ConfigFile:     routePath,
		KnownHostsFile: filepath.Join(dir, "known_hosts"),
		HostKeyAlias:   "p4-ssh-box",
		IdentityFile:   filepath.Join(dir, "box.pub"),
		IdentityAgent:  filepath.Join(dir, "agent.sock"),
	}, true, "")
	if err != nil {
		t.Fatalf("SSHArguments: %v", err)
	}
	eff := effectiveSSHOptions(t, args)
	if got := eff["hostname"]; len(got) != 1 || got[0] != "box.internal" {
		t.Fatalf("effective hostname = %v, want [box.internal]", got)
	}
	if got := eff["port"]; len(got) != 1 || got[0] != "2200" {
		t.Fatalf("effective port = %v, want [2200]", got)
	}
	if got := eff["identityfile"]; len(got) != 1 || got[0] != filepath.Join(dir, "box.pub") {
		t.Fatalf("effective identityfile = %v, want [%s]", got, filepath.Join(dir, "box.pub"))
	}
	if got := eff["certificatefile"]; len(got) != 0 {
		t.Fatalf("effective certificatefile = %v, want none", got)
	}

	// 2. Refuses ProxyJump, ProxyCommand, and PermitLocalCommand + LocalCommand.
	for _, directive := range []string{
		"ProxyJump jump.example",
		"ProxyCommand nc %h %p",
	} {
		pcfg := writeUserCfg("HostName box.internal", directive)
		err := WriteRoute(ctx, filepath.Join(dir, "route-proxy"), SSHAddress{Host: "box"}, RouteAuthKey, pcfg)
		var domainErr *Error
		if !errors.As(err, &domainErr) || domainErr.Message == nil || domainErr.Message.Key != "needsJump" {
			t.Fatalf("directive %q: got err=%v, want needsJump", directive, err)
		}
	}
	localCmdCfg := writeUserCfg("HostName box.internal", "PermitLocalCommand yes", "LocalCommand id")
	if err := WriteRoute(ctx, filepath.Join(dir, "route-localcmd"), SSHAddress{Host: "box"}, RouteAuthKey, localCmdCfg); err == nil {
		t.Fatalf("expected PermitLocalCommand + LocalCommand to be refused")
	}

	// 3. Password host route turns off every sign-in method.
	pwdCfg := writeUserCfg("HostName box.internal")
	pwdRoute := filepath.Join(dir, "route-pwd")
	if err := WriteRoute(ctx, pwdRoute, SSHAddress{Host: "box"}, RouteAuthPassword, pwdCfg); err != nil {
		t.Fatalf("WriteRoute password: %v", err)
	}
	pwdArgs, err := SSHArguments(PiEnvTarget{
		Host:           "box",
		ConfigFile:     pwdRoute,
		KnownHostsFile: filepath.Join(dir, "known_hosts"),
		HostKeyAlias:   "p4-ssh-box",
		ControlPath:    filepath.Join(dir, "m"),
	}, true, "")
	if err != nil {
		t.Fatalf("SSHArguments password: %v", err)
	}
	pwdEff := effectiveSSHOptions(t, pwdArgs)
	if got := pwdEff["passwordauthentication"]; len(got) != 1 || got[0] != "no" {
		t.Fatalf("passwordauthentication = %v, want [no]", got)
	}
	if got := pwdEff["kbdinteractiveauthentication"]; len(got) != 1 || got[0] != "no" {
		t.Fatalf("kbdinteractiveauthentication = %v, want [no]", got)
	}
	if got := pwdEff["identityagent"]; len(got) != 1 || got[0] != "none" {
		t.Fatalf("identityagent = %v, want [none]", got)
	}
	if got := pwdEff["pubkeyauthentication"]; len(got) != 1 || (got[0] != "no" && got[0] != "false") {
		t.Fatalf("pubkeyauthentication = %v, want [no/false]", got)
	}
}
