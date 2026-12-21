package ssh

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestSecurityArgvInjectionAndDelimiter(t *testing.T) {
	dir := t.TempDir()
	kh := filepath.Join(dir, "known_hosts")

	// 1. Valid target always places `--` directly before host and disables dangerous SSH options.
	args, err := SSHArguments(PiEnvTarget{
		Host:           "box.example.com",
		User:           "alice",
		Port:           2222,
		KnownHostsFile: kh,
		HostKeyAlias:   "p4-ssh-box1",
	}, true, "")
	if err != nil {
		t.Fatalf("SSHArguments valid: %v", err)
	}
	if len(args) < 2 || args[len(args)-2] != "--" || args[len(args)-1] != "box.example.com" {
		t.Fatalf("expected argv to end with [-- box.example.com], got %v", args[len(args)-2:])
	}
	joined := strings.Join(args, " ")
	for _, required := range []string{
		"PermitLocalCommand=no",
		"RemoteCommand=none",
		"ClearAllForwardings=yes",
		"ForwardAgent=no",
		"ForwardX11=no",
		"ControlMaster=no",
		"GlobalKnownHostsFile=none",
		"KnownHostsCommand=none",
		"StrictHostKeyChecking=yes",
	} {
		if !strings.Contains(joined, required) {
			t.Fatalf("SSHArguments missing required hardening option %q", required)
		}
	}

	// 2. Leading `-` and option injection in host, user, identityFile, hostKeyAlias, configFile, controlPath.
	badHosts := []string{
		"",
		"-oProxyCommand=id",
		"-Jevil.example",
		"-F/etc/passwd",
		"box -oLocalCommand=id",
		"box\nProxyCommand id",
		"box\r\nPermitLocalCommand yes",
		"box\x00evil",
		"ProxyCommand=touch/tmp/pwn",
		"LocalCommand=id",
		"PermitLocalCommand=yes",
		"box;id",
		"box|id",
		"$(id)",
	}
	for _, h := range badHosts {
		if err := ValidateHostName(h); err == nil {
			t.Fatalf("ValidateHostName(%q) succeeded, want error", h)
		}
		if _, err := SSHArguments(PiEnvTarget{
			Host:           h,
			KnownHostsFile: kh,
			HostKeyAlias:   "p4-ssh-x",
		}, true, ""); err == nil {
			t.Fatalf("SSHArguments accepted malicious host %q", h)
		}
	}

	badUsers := []string{
		"-oProxyCommand=id",
		"-lroot",
		"alice bob",
		"alice\nProxyCommand id",
		"alice\x00",
		"ProxyCommand=id",
		"alice;id",
	}
	for _, u := range badUsers {
		if err := ValidateUser(u); err == nil {
			t.Fatalf("ValidateUser(%q) succeeded, want error", u)
		}
		if _, err := SSHArguments(PiEnvTarget{
			Host:           "box.example.com",
			User:           u,
			KnownHostsFile: kh,
			HostKeyAlias:   "p4-ssh-x",
		}, true, ""); err == nil {
			t.Fatalf("SSHArguments accepted malicious user %q", u)
		}
	}

	badIdentityFiles := []string{
		"-oProxyCommand=id",
		"-i/etc/shadow",
		"/tmp/key\nProxyCommand id",
		"/tmp/key\" -oPermitLocalCommand=yes",
		"/tmp/key\x00",
		"ProxyCommand=sh",
		"LocalCommand=sh",
		"PermitLocalCommand=yes",
	}
	for _, idf := range badIdentityFiles {
		if err := ValidateIdentityFile(idf); err == nil {
			t.Fatalf("ValidateIdentityFile(%q) succeeded, want error", idf)
		}
		if _, err := SSHArguments(PiEnvTarget{
			Host:           "box.example.com",
			IdentityFile:   idf,
			KnownHostsFile: kh,
			HostKeyAlias:   "p4-ssh-x",
		}, true, ""); err == nil {
			t.Fatalf("SSHArguments accepted malicious identityFile %q", idf)
		}
	}

	// 3. Path traversal & flag injection in SSHHostID.
	badIDs := []SSHHostID{
		"",
		"-evil",
		"../etc/passwd",
		"foo/bar",
		`foo\bar`,
		"..",
		"a..b",
		"host name",
		"host\nid",
	}
	facet, _, _, _ := newTestServerFacet(t, map[PersonID]bool{"owner": true})
	ownerID := PersonID("owner")
	for _, id := range badIDs {
		if err := ValidateHostID(id); err == nil {
			t.Fatalf("ValidateHostID(%q) succeeded, want error", id)
		}
		if err := facet.Access.Create(context.Background(), id, SSHAddress{Host: "box"}, nil, SignInChoice{Kind: SignInSystem}, &ownerID); err == nil {
			t.Fatalf("Access.Create accepted malicious host id %q", id)
		}
		if _, err := facet.Access.Prepare(context.Background(), id); err == nil {
			t.Fatalf("Access.Prepare accepted malicious host id %q", id)
		}
		if err := facet.Access.Forget(context.Background(), id); err == nil {
			t.Fatalf("Access.Forget accepted malicious host id %q", id)
		}
	}

	// 4. WriteResolvedRoute refuses newline/directive injection in hostname or user.
	for _, badRoute := range []Route{
		{Hostname: "box\nProxyCommand sh", Port: 22},
		{Hostname: "-evil", Port: 22},
		{Hostname: "box.internal", Port: 22, User: "root\nLocalCommand id"},
		{Hostname: "box.internal", Port: 22, User: "-oPermitLocalCommand=yes"},
		{Hostname: "box.internal", Port: 22, Proxy: true},
	} {
		if err := WriteResolvedRoute(filepath.Join(dir, "bad-route"), SSHAddress{Host: "box"}, badRoute, RouteAuthKey); err == nil {
			t.Fatalf("WriteResolvedRoute accepted dangerous route %+v", badRoute)
		}
	}

	// 5. ParseSSHConfigGOutput flags ProxyJump, ProxyCommand, and PermitLocalCommand+LocalCommand.
	for _, sample := range []string{
		"hostname box.internal\nport 22\nproxyjump bastion\n",
		"hostname box.internal\nport 22\nproxycommand nc %h %p\n",
		"hostname box.internal\nport 22\npermitlocalcommand yes\nlocalcommand /bin/evil\n",
	} {
		r := ParseSSHConfigGOutput(SSHAddress{Host: "box"}, sample)
		if !r.Proxy {
			t.Fatalf("expected Proxy=true for ssh -G output:\n%s", sample)
		}
	}
}
