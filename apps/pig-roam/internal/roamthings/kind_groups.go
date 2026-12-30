package roamthings

import (
	"slices"
	"strings"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// Grouping a place's things by kind or interface heading, ordered override first,
// then onePerPlace, then the rest, each by title.
// Upstream: apps/p4/src/things/kind-groups.ts.

// KindGroup is either a single kind or an interface group under its heading.
type KindGroup struct {
	Kind  string // "kind" | "interface"
	Key   string // kind name or interface name
	Title string
	Icon  string
}

// KindGrouping resolves each kind's group (cached by key) and sort rank.
type KindGrouping struct {
	GroupOf func(kind string) KindGroup
	// RankOf returns 0 for override kinds, 1 for onePerPlace kinds, 2 for any other.
	RankOf func(kind string) int
}

// GroupedRows pairs a KindGroup with its rows in their original order.
type GroupedRows[R any] struct {
	Group KindGroup
	Rows  []R
}

// KindGroupingInputs supplies kind metadata, interface headings, and localized titles/icons.
type KindGroupingInputs struct {
	Kinds     map[string]AdvertisedKindView
	HeadingOf func(kind string) *InterfaceHeading
	KindTitle func(kind string) string
	KindIcon  func(kind string) string
	Text      func(msg contracts.MessageData) string
}

// NewKindGrouping constructs a KindGrouping over inputs, caching one KindGroup per key.
func NewKindGrouping(inputs KindGroupingInputs) KindGrouping {
	made := make(map[string]KindGroup)
	return KindGrouping{
		GroupOf: func(kind string) KindGroup {
			var heading *InterfaceHeading
			if inputs.HeadingOf != nil {
				heading = inputs.HeadingOf(kind)
			}
			key := kind
			if heading != nil {
				key = heading.Interface.Name
			}
			if known, ok := made[key]; ok {
				return known
			}
			var group KindGroup
			if heading == nil {
				title := kind
				if inputs.KindTitle != nil {
					title = inputs.KindTitle(kind)
				}
				icon := ""
				if inputs.KindIcon != nil {
					icon = inputs.KindIcon(kind)
				}
				group = KindGroup{Kind: "kind", Key: key, Title: title, Icon: icon}
			} else {
				title := heading.Interface.Name
				if inputs.Text != nil {
					title = inputs.Text(heading.Title)
				}
				group = KindGroup{Kind: "interface", Key: key, Title: title, Icon: heading.Icon}
			}
			made[key] = group
			return group
		},
		RankOf: func(kind string) int {
			view, ok := inputs.Kinds[kind]
			if !ok {
				return 2
			}
			if view.Override {
				return 0
			}
			if view.OnePerPlace {
				return 1
			}
			return 2
		},
	}
}

// GroupRows partitions rows into groups by grouping, preserving row order within each group,
// and ordering groups by lowest member rank then title.
func GroupRows[R any](rows []R, kindOf func(R) string, grouping KindGrouping) []GroupedRows[R] {
	type bucket struct {
		group KindGroup
		rows  []R
		rank  int
	}
	byKey := make(map[string]*bucket)
	var list []*bucket
	for _, row := range rows {
		kind := kindOf(row)
		group := grouping.GroupOf(kind)
		rank := grouping.RankOf(kind)
		b, ok := byKey[group.Key]
		if !ok {
			b = &bucket{group: group, rows: []R{row}, rank: rank}
			byKey[group.Key] = b
			list = append(list, b)
		} else {
			b.rows = append(b.rows, row)
			if rank < b.rank {
				b.rank = rank
			}
		}
	}
	slices.SortFunc(list, func(a, b *bucket) int {
		if a.rank != b.rank {
			if a.rank < b.rank {
				return -1
			}
			return 1
		}
		// Case-insensitive locale-like sort matching JS localeCompare fallback with tie-break.
		al, bl := strings.ToLower(a.group.Title), strings.ToLower(b.group.Title)
		if c := strings.Compare(al, bl); c != 0 {
			return c
		}
		return strings.Compare(a.group.Title, b.group.Title)
	})
	out := make([]GroupedRows[R], len(list))
	for i, b := range list {
		out[i] = GroupedRows[R]{Group: b.group, Rows: b.rows}
	}
	return out
}
