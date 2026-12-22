package ssh

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var reHostLine = regexp.MustCompile(`(?i)^\s*Host\s+(.+)$`)

// ParseConfigAliases extracts literal Host aliases from SSH config text in file order,
// omitting wildcard/negated patterns (`*`, `?`, `!`), leading `-`, and not following Include.
// Upstream: apps/p4/plugins/ssh/config-hosts.ts:20-30 (`configHosts` alias parsing).
func ParseConfigAliases(text string) []string {
	seen := make(map[string]struct{})
	aliases := make([]string, 0)
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		m := reHostLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		for _, alias := range strings.Fields(strings.TrimSpace(m[1])) {
			if strings.HasPrefix(alias, "#") {
				break
			}
			if strings.ContainsAny(alias, "*?!") || strings.HasPrefix(alias, "-") {
				continue
			}
			if _, dup := seen[alias]; dup {
				continue
			}
			seen[alias] = struct{}{}
			aliases = append(aliases, alias)
		}
	}
	return aliases
}

// ConfigHostsFromFile reads literal Host aliases from configPath and resolves each alias's
// port and user via `ssh -G -F <configPath> -- <alias>` (or default ssh config if useExplicitFlag is false).
// Upstream: apps/p4/plugins/ssh/config-hosts.ts:19-49 (`configHosts`).
func ConfigHostsFromFile(ctx context.Context, configPath string, sshBin string) ([]ConfigHost, error) {
	if configPath == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return []ConfigHost{}, nil
		}
		configPath = filepath.Join(home, ".ssh", "config")
	}
	raw, err := os.ReadFile(configPath)
	if err != nil {
		return []ConfigHost{}, nil
	}
	aliases := ParseConfigAliases(string(raw))
	if len(aliases) == 0 {
		return []ConfigHost{}, nil
	}
	if sshBin == "" {
		sshBin = "ssh"
	}

	out := make([]ConfigHost, 0, len(aliases))
	for _, alias := range aliases {
		if err := ValidateHostName(alias); err != nil {
			continue
		}
		args := []string{"-G", "-F", configPath, "--", alias}
		cmd := exec.CommandContext(ctx, sshBin, args...)
		var stdout bytes.Buffer
		cmd.Stdout = &stdout
		printed := ""
		if err := cmd.Run(); err == nil {
			printed = stdout.String()
		}
		entry := ConfigHost{Alias: alias}
		if printed != "" {
			option := func(name string) (string, bool) {
				prefix := name + " "
				for _, line := range strings.Split(printed, "\n") {
					if strings.HasPrefix(line, prefix) {
						return strings.TrimSpace(line[len(prefix):]), true
					}
				}
				return "", false
			}
			if pStr, ok := option("port"); ok {
				if p, err := strconv.Atoi(pStr); err == nil && p >= MinPort && p <= MaxPort {
					entry.Port = p
				}
			}
			if u, ok := option("user"); ok && u != "" {
				entry.User = u
			}
		}
		out = append(out, entry)
	}
	return out, nil
}

// ConfigHostsService serves SshConfigHosts for owners only.
// Upstream: apps/p4/plugins/ssh/config-hosts.ts:14-16 (`serveConfigHosts`).
type ConfigHostsService struct {
	Owners     OwnerChecker
	ConfigPath string
	SSHBin     string
}

// List returns the configured SSH aliases if caller is an owner; otherwise ErrForbidden.
func (s *ConfigHostsService) List(ctx context.Context, caller Caller) ([]ConfigHost, error) {
	if caller.Kind != CallerPerson || s.Owners == nil {
		msg := Message("systemOwnerOnly")
		return nil, forbiddenErr("ssh: only an owner may list ssh config hosts", &msg)
	}
	ok, err := s.Owners.IsOwner(ctx, caller.Person)
	if err != nil {
		return nil, err
	}
	if !ok {
		msg := Message("systemOwnerOnly")
		return nil, forbiddenErr("ssh: only an owner may list ssh config hosts", &msg)
	}
	return ConfigHostsFromFile(ctx, s.ConfigPath, s.SSHBin)
}
