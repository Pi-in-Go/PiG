package roamsessions

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/state"
)

// `RecentFolders { machine }` on the server: a person's own recent folders on
// a machine, newest first, up to `RecentFoldersLimit` (5), read live from the
// agent store's `recent.ofMachine` query while held. For a person only, whose
// rows come from the principal, never from params.
// Upstream: apps/p4/plugins/sessions/recent.ts.

// AdmitRecentFolders enforces RecentFolders admission: any person principal is
// admitted; workers, server, and invalid principals are denied with `noRecent`.
// Upstream: apps/p4/plugins/sessions/recent.ts (`admitPerson`).
func AdmitRecentFolders(principal data.Principal) delta.JsonValue {
	parsed, ok := base.ParsePrincipal(principal)
	if ok && parsed.Kind == "person" {
		return host.Allow(delta.NewJsonObject(0))
	}
	return host.Deny("sessions: only a person has recent folders", Message("noRecent"))
}

// ServeRecentFolders serves `RecentFolders` (`pi.sessions.recent-folders`) on h,
// reading each person's folders live from `agentStore`'s `recent.ofMachine`
// named query (taking `{ person, machine }`, returning up to RecentFoldersLimit
// folder path strings newest first).
// Upstream: apps/p4/plugins/sessions/recent.ts (`serveRecentFolders`).
func ServeRecentFolders(h host.FacetHost, agentStore *contracts.Contract) error {
	if agentStore == nil {
		return fmt.Errorf("roamsessions: ServeRecentFolders requires a non-nil agentStore contract")
	}
	return h.Serve(
		RecentFolders,
		host.AdmittedFactory(func(params *delta.JsonObject, principal data.Principal, _ host.AdmittedValue, self host.Self) (contracts.MembersImplementation, error) {
			parsed, ok := base.ParsePrincipal(principal)
			if !ok || parsed.Kind != "person" {
				return contracts.MembersImplementation{}, forbiddenErr("sessions: only a person has recent folders", Message("noRecent"))
			}
			machine := jsonStr(params, "machine")
			storeRef := self.Get(agentStore, delta.NewJsonObject(0))
			qs := storeRef.Queries("recent")
			q := qs["ofMachine"]
			if q == nil {
				return contracts.MembersImplementation{}, invalidArgs("sessions: missing query recent.ofMachine")
			}
			rowsSource := self.LiveQuery(
				q,
				delta.JsonObjectOf("person", string(parsed.Person), "machine", machine),
				RecentFoldersLimit,
			)
			folders := self.Derive([]any{rowsSource}, func(values []any) (delta.JsonValue, error) {
				if len(values) == 0 {
					return []any{}, nil
				}
				obj, ok := values[0].(*delta.JsonObject)
				if !ok || obj == nil {
					return []any{}, nil
				}
				rows, ok := obj.Value("rows").([]any)
				if !ok {
					return []any{}, nil
				}
				out := make([]any, len(rows))
				copy(out, rows)
				return out, nil
			})
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"folders": folders,
				},
			}, nil
		}),
		host.ServeOptions{
			Admit: func(_ *delta.JsonObject, principal data.Principal, _ host.AdmitSelf) (chord.Watchable[delta.JsonValue], error) {
				return host.Expose(state.NewConstant(AdmitRecentFolders(principal))), nil
			},
		},
	)
}
