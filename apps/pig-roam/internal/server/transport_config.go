// SPDX-License-Identifier: MIT

package server

import (
	"fmt"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/transport"
)

// ResolveTransportSpecs translates the canonical transport.active selection in
// base.ResolvedStartupConfig into validated server.TransportBackendSpec entries.
//
// Active transport names and duplicates are validated once in
// base.ResolveStartupConfig. No transports are active by default, and no remote
// binding, identity, or driver is synthesized. Plaintext LAN (TrustedLAN=true,
// TLSRequired=false) is derived only when LAN is explicitly active, the bind
// host is non-loopback with explicit allowRemote satisfying ValidateBind, and
// the active lane policy permits that transport.
func ResolveTransportSpecs(cfg base.ResolvedStartupConfig) ([]TransportBackendSpec, error) {
	if len(cfg.ActiveTransports) == 0 {
		return nil, nil
	}

	lane, err := transport.ParseLane(string(cfg.Lane))
	if err != nil {
		return nil, err
	}
	policy := transport.DefaultLanePolicy(lane)

	specs := make([]TransportBackendSpec, 0, len(cfg.ActiveTransports))
	for _, kind := range cfg.ActiveTransports {
		var spec TransportBackendSpec
		switch kind {
		case transport.BackendLAN:
			host := strings.TrimSpace(cfg.Host)
			if err := ValidateBind(host, cfg.AllowRemote); err != nil {
				return nil, fmt.Errorf("transport %q: %w", kind, err)
			}
			if !cfg.AllowRemote || host == "" || transport.IsLoopbackHost(host) {
				return nil, fmt.Errorf("transport %q requires explicit non-loopback host and allowRemote", kind)
			}
			// pig-roam's HTTP listener serves plain HTTP without TLS termination;
			// derive TrustedLAN=true, TLSRequired=false only when the bind contract
			// and lane policy permit plaintext LAN so LANBackend advertises http://
			// rather than fabricating an https:// URL.
			spec = TransportBackendSpec{
				Kind: transport.BackendLAN,
				Config: transport.BackendConfig{
					Lane:        lane,
					BindHost:    host,
					ListenPort:  cfg.Port,
					TrustedLAN:  true,
					TLSRequired: false,
				},
			}
		case transport.BackendTSNet:
			spec = TransportBackendSpec{
				Kind: transport.BackendTSNet,
				Config: transport.BackendConfig{
					Lane:       lane,
					ListenPort: cfg.Port,
				},
			}
		case transport.BackendProxy:
			return nil, fmt.Errorf("transport %q is unsupported via pi.json transport.active: requires explicit allowed hosts configuration", kind)
		case transport.BackendIroh, transport.BackendPortal:
			return nil, fmt.Errorf("transport %q is unsupported via pi.json transport.active: no built-in driver (requires explicit TransportBackendSpec.Backend provider)", kind)
		default:
			return nil, fmt.Errorf("unknown transport %q", kind)
		}

		if err := policy.ValidateBackend(spec.Kind, spec.Config); err != nil {
			return nil, fmt.Errorf("transport %q rejected by lane %q: %w", spec.Kind, lane, err)
		}
		specs = append(specs, spec)
	}

	return specs, nil
}
