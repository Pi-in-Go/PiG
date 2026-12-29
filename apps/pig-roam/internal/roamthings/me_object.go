package roamthings

// The Me object: who the caller is, for themselves.
// Upstream: apps/p4/src/things/me-object.ts.

// MeValue describes who the caller is (either "person" with live name & owner flag, or "agent").
type MeValue struct {
	Kind    string `json:"kind"` // "person" | "agent"
	Person  string `json:"person,omitempty"`
	Name    string `json:"name,omitempty"`
	Owner   bool   `json:"owner,omitempty"`
	Session string `json:"session,omitempty"`
}

// ErrMeForbidden is returned when the server principal attempts to hold Me.
var ErrMeForbidden = newForbidden("things: `Me` is a person's or an agent's")

// MeOf resolves Me for principal against c:
// - worker -> {kind:"agent", session}
// - server -> forbidden
// - person -> {kind:"person", person, name: row.Name ?? principal.Name, owner: row.Owner == 1}
func MeOf(c *Caches, principal Principal) (MeValue, error) {
	switch principal.Kind {
	case "worker":
		return MeValue{Kind: "agent", Session: principal.Session}, nil
	case "server":
		return MeValue{}, ErrMeForbidden
	case "person":
		name := principal.Name
		owner := false
		if row, ok := c.Persons[principal.Person]; ok {
			name = row.Name
			owner = row.Owner == 1
		}
		return MeValue{
			Kind:   "person",
			Person: principal.Person,
			Name:   name,
			Owner:  owner,
		}, nil
	default:
		return MeValue{}, ErrMeForbidden
	}
}
