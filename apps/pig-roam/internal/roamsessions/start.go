package roamsessions

import (
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/state"
)

// `SessionStart` served on a session's worker: what the server's start pass
// holds to start the worker; it holds nothing and gives nothing, so answering
// it means the worker's host is up. The server only: nobody else starts a
// worker this way.
// Upstream: apps/p4/plugins/sessions/start.ts.

// AdmitStart returns the admission decision for SessionStart: server only.
func AdmitStart(principal data.Principal) delta.JsonValue {
	parsed, ok := base.ParsePrincipal(principal)
	if ok && parsed.Kind == "server" {
		return host.Allow(delta.NewJsonObject(0))
	}
	return host.Deny("sessions: the server only starts a worker")
}

// ServeStart serves `SessionStart` (`pi.sessions.start`) on h.
// Upstream: apps/p4/plugins/sessions/start.ts (`serveStart`).
func ServeStart(h host.FacetHost) error {
	return h.Serve(
		SessionStart,
		host.AdmittedFactory(func(_ *delta.JsonObject, _ data.Principal, _ host.AdmittedValue, _ host.Self) (contracts.MembersImplementation, error) {
			return contracts.MembersImplementation{}, nil
		}),
		host.ServeOptions{
			Admit: func(_ *delta.JsonObject, principal data.Principal, _ host.AdmitSelf) (chord.Watchable[delta.JsonValue], error) {
				return host.Expose(state.NewConstant(AdmitStart(principal))), nil
			},
		},
	)
}
