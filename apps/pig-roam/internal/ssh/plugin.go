// Package ssh ports upstream apps/p4/plugins/ssh (the SSH host kind) to Go: the
// host's contract and validation, its store, the hosts' one writer (trusted keys,
// Pi's private ssh-agent, master connections for password hosts, staged secrets,
// Test connection), the server's connector, each person's drafts, the owners' ssh
// aliases, the workers' targets and the workers' own connections.
//
// Everything the p4 framework supplies upstream (the vault, the things layer's
// answers, pi-env's connection and daemons) is an interface here, so each module
// is testable on its own. Every argv handed to ssh, ssh-add, ssh-agent or
// ssh-keygen is built from validated words: no field may begin with `-`, hold
// whitespace or control characters, and the host always follows `--`.
package ssh

// PluginName is the ssh plugin's declared name (`pi.ssh`).
// Upstream: apps/p4/plugins/ssh/plugin.ts:7.
const PluginName = "pi.ssh"

// PluginID builds a `pi.ssh.<short>` identifier.
// Upstream: apps/p4/plugins/ssh/plugin.ts:7.
func PluginID(short string) string {
	return PluginName + "." + short
}

// HostKindName is the SSH host kind's name (`pi.ssh.host`).
// Upstream: apps/p4/plugins/ssh/contract.ts:1072.
var HostKindName = PluginID("host")
