package roamthings

import (
	"context"
	"slices"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// Page-side list hold projections: WholeHold, PagedHold, empty-window auto-more state,
// deduplicated AgentPages, and filter/param helpers.
// Upstream: apps/p4/src/things/lists-page.ts.

// ListHoldKind is the state of a page list hold.
type ListHoldKind string

const (
	ListHoldLoading ListHoldKind = "loading"
	ListHoldDenied  ListHoldKind = "denied"
	ListHoldFailed  ListHoldKind = "failed"
	ListHoldReady   ListHoldKind = "ready"
)

// WholeHold is the resolved state of a whole list on the page.
type WholeHold[R any] struct {
	Kind  ListHoldKind
	Rows  []R
	Error error
}

// PagedHold is the resolved state of a paged list on the page.
type PagedHold[R any] struct {
	Kind      ListHoldKind
	Rows      []R
	MoreAfter bool
	More      func(ctx context.Context) error
	Error     error
}

// ListFrom constrains where things in a list come from ("", "here", or "above").
type ListFrom string

const (
	ListFromAll   ListFrom = ""
	ListFromHere  ListFrom = "here"
	ListFromAbove ListFrom = "above"
)

// ListScreen identifies which screen a paged list belongs to.
type ListScreen struct {
	Screen string
}

// ResolveScreen returns opts.Screen if non-empty, else fallback.
func ResolveScreen(opts ListScreen, fallback string) string {
	if opts.Screen != "" {
		return opts.Screen
	}
	return fallback
}

// WholeHoldFrom projects a HoldAnswer and optional rows slice into WholeHold.
func WholeHoldFrom[R any](hold HoldAnswer[[]R], hasRows bool) WholeHold[R] {
	switch hold.Kind {
	case HoldRefused:
		return WholeHold[R]{Kind: ListHoldFailed, Error: hold.Error}
	case HoldDenied:
		return WholeHold[R]{Kind: ListHoldDenied}
	case HoldReady:
		if !hasRows {
			return WholeHold[R]{Kind: ListHoldLoading}
		}
		return WholeHold[R]{Kind: ListHoldReady, Rows: hold.Ref}
	default:
		return WholeHold[R]{Kind: ListHoldLoading}
	}
}

// PagedValue is the raw paged list snapshot delivered by a server list object.
type PagedValue[R any] struct {
	Rows      []R
	MoreAfter bool
}

// PagedHoldFrom projects a HoldAnswer, optional PagedValue, optional refused-more error,
// and more callback into PagedHold. An empty window with MoreAfter==true stays loading
// so no false empty state is rendered before the next page arrives.
func PagedHoldFrom[R any](
	hold HoldAnswer[struct{}],
	list *PagedValue[R],
	moreErr error,
	more func(ctx context.Context) error,
) PagedHold[R] {
	switch hold.Kind {
	case HoldRefused:
		return PagedHold[R]{Kind: ListHoldFailed, Error: hold.Error}
	case HoldDenied:
		return PagedHold[R]{Kind: ListHoldDenied}
	case HoldReady:
		if list == nil {
			return PagedHold[R]{Kind: ListHoldLoading}
		}
		if moreErr != nil {
			return PagedHold[R]{Kind: ListHoldFailed, Error: moreErr}
		}
		if len(list.Rows) == 0 && list.MoreAfter {
			return PagedHold[R]{Kind: ListHoldLoading}
		}
		return PagedHold[R]{
			Kind:      ListHoldReady,
			Rows:      list.Rows,
			MoreAfter: list.MoreAfter,
			More:      more,
		}
	default:
		return PagedHold[R]{Kind: ListHoldLoading}
	}
}

// AppendedPickerRows appends more to rows, dropping any row whose PartyKey is already in rows.
func AppendedPickerRows(rows, more []things.PickerRow) []things.PickerRow {
	shown := make(map[string]struct{}, len(rows))
	out := make([]things.PickerRow, 0, len(rows)+len(more))
	for _, r := range rows {
		shown[r.PartyKey] = struct{}{}
		out = append(out, r)
	}
	for _, r := range more {
		if _, dup := shown[r.PartyKey]; !dup {
			shown[r.PartyKey] = struct{}{}
			out = append(out, r)
		}
	}
	return out
}

// AgentPages tracks paginated AgentsPicker state across queries and `more` loads.
type AgentPages struct {
	Query string
	Rows  []things.PickerRow
	Next  *things.PickCursor
}

// ApplyFirstPage replaces the accumulated pages for query.
func (a *AgentPages) ApplyFirstPage(query string, page things.AgentsPage) {
	a.Query = query
	a.Rows = slices.Clone(page.Rows)
	a.Next = page.Next
}

// AppendNextPage merges a subsequent page into a if query still matches.
func (a *AgentPages) AppendNextPage(query string, page things.AgentsPage) {
	if a.Query != query {
		return
	}
	a.Rows = AppendedPickerRows(a.Rows, page.Rows)
	a.Next = page.Next
}

// FormatRolePlacesKinds encodes kind names as the sorted comma-joined RolePlaces param string.
func FormatRolePlacesKinds(kinds []string) string {
	cp := slices.Clone(kinds)
	slices.Sort(cp)
	return strings.Join(cp, ",")
}
