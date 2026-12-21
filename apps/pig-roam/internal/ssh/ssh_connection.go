package ssh

import "fmt"

// SSHConnecting supplies the pi-env sshConnection factory and daemon registry.
// Upstream: apps/p4/plugins/ssh/ssh-connection.ts (`SshConnecting`).
type SSHConnecting struct {
	SSHConnection func(options SSHConnectOptions) SSHConnectionResult
	PiEnvDaemons  func() PiEnvDaemons
}

// ConnectTo builds a new pi-env SSH connection for target, stripping Revision
// and wiring daemon resolution via connecting.PiEnvDaemons.
// Upstream: apps/p4/plugins/ssh/ssh-connection.ts:14-18 (`connectTo`).
func ConnectTo(target SSHTarget, connecting SSHConnecting) SSHConnectionResult {
	opts := SSHConnectOptions{
		PiEnvTarget: target.PiEnvTarget(),
		Binary: func(remote RemotePlatform) (string, error) {
			return daemonOf(remote, connecting.PiEnvDaemons())
		},
	}
	return connecting.SSHConnection(opts)
}

// FilesOf returns the file namespace of SSH host machine's environments (`pi.ssh:<machine>`).
// Upstream: apps/p4/plugins/ssh/ssh-connection.ts:21-23 (`filesOf`).
func FilesOf(machine SSHHostID) string {
	return "pi.ssh:" + string(machine)
}

// daemonOf resolves the daemon binary for remote or fails naming `<platform>-<arch>`.
// Upstream: apps/p4/plugins/ssh/ssh-connection.ts:26-30 (`daemonOf`).
func daemonOf(remote RemotePlatform, daemons PiEnvDaemons) (string, error) {
	if daemons != nil {
		if bin, ok := daemons.For(remote); ok && bin != "" {
			return bin, nil
		}
	}
	return "", fmt.Errorf("ssh: no pi-env daemon for %s-%s here", remote.Platform, remote.Arch)
}
