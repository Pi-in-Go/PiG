package ssh

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// Route is where ssh connects for an SSHAddress according to the server user's ssh config.
// Upstream: apps/p4/plugins/ssh/route.ts:17-23 (`Route`).
type Route struct {
	Hostname string
	Port     int
	User     string
	// Proxy is true if ssh config routes through ProxyJump, ProxyCommand, or LocalCommand.
	Proxy bool
}

// RouteAuth chooses whether a route file is for key auth or password-over-master auth.
// Upstream: apps/p4/plugins/ssh/route.ts:55 (`RouteAuth`).
type RouteAuth string

const (
	RouteAuthKey      RouteAuth = "key"
	RouteAuthPassword RouteAuth = "password"
)

// NoSignIn disables every authentication method in a password host's route file so worker
// connections run strictly over the server's ControlMaster or fail.
// Upstream: apps/p4/plugins/ssh/route.ts:58-65 (`NO_SIGN_IN`).
var NoSignIn = []string{
	"PubkeyAuthentication no",
	"PasswordAuthentication no",
	"KbdInteractiveAuthentication no",
	"GSSAPIAuthentication no",
	"HostbasedAuthentication no",
	"IdentityAgent none",
}

// RouteOf resolves address via `ssh -G` (using userConfig instead of default config when non-empty).
// Upstream: apps/p4/plugins/ssh/route.ts:26-52 (`routeOf`).
func RouteOf(ctx context.Context, address SSHAddress, userConfig string) (Route, error) {
	return routeOfWithSSH(ctx, "ssh", address, userConfig)
}

func routeOfWithSSH(ctx context.Context, sshBin string, address SSHAddress, userConfig string) (Route, error) {
	if err := ValidateAddress(address); err != nil {
		return Route{}, err
	}
	args := []string{"-G"}
	if userConfig != "" {
		if err := checkSSHPath("user config", userConfig); err != nil {
			return Route{}, err
		}
		args = append(args, "-F", userConfig)
	}
	if address.User != "" {
		args = append(args, "-l", address.User)
	}
	if address.Port != 0 {
		args = append(args, "-p", strconv.Itoa(address.Port))
	}
	args = append(args, "--", address.Host)

	if sshBin == "" {
		sshBin = "ssh"
	}
	cmd := exec.CommandContext(ctx, sshBin, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return Route{}, fmt.Errorf("ssh: no route to %s: %s", address.Host, strings.TrimSpace(stderr.String()))
	}

	return ParseSSHConfigGOutput(address, stdout.String()), nil
}

// ParseSSHConfigGOutput parses the key-value lines emitted by `ssh -G`.
func ParseSSHConfigGOutput(address SSHAddress, printed string) Route {
	option := func(name string) (string, bool) {
		prefix := name + " "
		for _, line := range strings.Split(printed, "\n") {
			if strings.HasPrefix(line, prefix) {
				return strings.TrimSpace(line[len(prefix):]), true
			}
		}
		return "", false
	}
	through := func(val string, ok bool) bool {
		return ok && val != "" && val != "none"
	}

	hostname, ok := option("hostname")
	if !ok || hostname == "" {
		hostname = address.Host
	}
	port := address.Port
	if port == 0 {
		port = 22
	}
	if pStr, ok := option("port"); ok {
		if p, err := strconv.Atoi(pStr); err == nil && p >= MinPort && p <= MaxPort {
			port = p
		}
	}
	user, _ := option("user")
	pjVal, pjOK := option("proxyjump")
	pcVal, pcOK := option("proxycommand")
	lcVal, lcOK := option("localcommand")
	plcVal, plcOK := option("permitlocalcommand")
	hasLocalCmd := plcOK && strings.EqualFold(plcVal, "yes") && through(lcVal, lcOK)

	return Route{
		Hostname: hostname,
		Port:     port,
		User:     user,
		Proxy:    through(pjVal, pjOK) || through(pcVal, pcOK) || hasLocalCmd,
	}
}

// WriteRoute resolves address and writes an isolated SSH config file holding only Host,
// HostName, Port, optional User (and NoSignIn for password hosts). Refuses hosts routed
// through a jump host, ProxyCommand, or PermitLocalCommand.
// Upstream: apps/p4/plugins/ssh/route.ts:71-93 (`writeRoute`).
func WriteRoute(ctx context.Context, file string, address SSHAddress, auth RouteAuth, userConfig string) error {
	route, err := RouteOf(ctx, address, userConfig)
	if err != nil {
		return err
	}
	return WriteResolvedRoute(file, address, route, auth)
}

// WriteResolvedRoute validates and writes a pre-resolved Route to file with mode 0600.
func WriteResolvedRoute(file string, address SSHAddress, route Route, auth RouteAuth) error {
	if route.Proxy {
		msg := Message("needsJump")
		return invalidErr(fmt.Sprintf("ssh: %s is reached through a jump host or proxy", address.Host), &msg)
	}
	if err := ValidateSSHConfigValue("host", address.Host); err != nil {
		return err
	}
	if err := ValidateSSHConfigValue("hostname", route.Hostname); err != nil {
		return err
	}
	if route.Port < MinPort || route.Port > MaxPort {
		return invalidErr(fmt.Sprintf("ssh: invalid route port %d", route.Port), nil)
	}
	if route.User != "" {
		if err := ValidateSSHConfigValue("user", route.User); err != nil {
			return err
		}
	}

	lines := []string{
		"Host " + address.Host,
		"  HostName " + route.Hostname,
		"  Port " + strconv.Itoa(route.Port),
	}
	if route.User != "" {
		lines = append(lines, "  User "+route.User)
	}
	if auth == RouteAuthPassword {
		for _, line := range NoSignIn {
			lines = append(lines, "  "+line)
		}
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	return os.WriteFile(file, []byte(strings.Join(lines, "\n")+"\n"), 0o600)
}
