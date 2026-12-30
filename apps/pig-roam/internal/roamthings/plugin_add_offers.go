package roamthings

import (
	"slices"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// What "+ New" offers: Recommended here first, then More (Places and Things),
// grouping multi-kind interfaces and filtering by folded search words.
// Upstream: apps/p4/plugins/things/add-offers.ts.

// Offer is one offered thing kind or workspace kind in the "+ New" sheet.
type Offer struct {
	Makes      string // "thing" | "workspace"
	Kind       string
	Plugin     string
	Implements string
	Title      string
	Overrides  *string
	Overriding bool
}

// ThingChoice is one row of More's Things section: either a single Offer or an interface group.
type ThingChoice struct {
	Kind   string  // "offer" | "interface"
	Offer  *Offer  // Kind == "offer"
	Name   string  // Kind == "interface"
	Title  string  // Kind == "interface"
	Offers []Offer // Kind == "interface"
}

// Offered is the partitioned result shown by the "+ New" sheet.
type Offered struct {
	Recommended []Offer
	Places      []Offer
	Things      []ThingChoice
}

// KindsRead holds the advertised thing kinds and workspace kinds read by OffersFrom.
type KindsRead struct {
	Kinds          map[string]AdvertisedKindView
	WorkspaceKinds map[string]WorkspaceKindPluginView
}

// WorkspaceKindPluginView is the subset of WorkspaceKindView read by OffersFrom.
type WorkspaceKindPluginView struct {
	Plugin string
}

// Above describes what the place's things list reports for override kinds.
type Above struct {
	Known bool // false represents upstream { kind: "unknown" }
	Rows  []ThingListRow
}

// OffersFrom turns makes into Offer slices, narrowed to optional wanted (kind or interface name),
// applying override state from above. Unknown above suppresses override kinds rather than pretending none applies.
func OffersFrom(
	makes []string,
	read KindsRead,
	wanted string,
	above Above,
	titleOf func(kind string) string,
) []Offer {
	var out []Offer
	for _, name := range makes {
		kind, hasKind := read.Kinds[name]
		wsKind, hasWS := read.WorkspaceKinds[name]
		face := NoKind
		if hasKind {
			face = kind.Implements
		}
		if wanted != "" && wanted != name && wanted != face {
			continue
		}
		title := name
		if titleOf != nil {
			title = titleOf(name)
		}
		if hasWS {
			out = append(out, Offer{
				Makes:      "workspace",
				Kind:       name,
				Plugin:     wsKind.Plugin,
				Implements: face,
				Title:      title,
			})
			continue
		}
		if !hasKind {
			continue
		}
		if !kind.Override {
			out = append(out, Offer{
				Makes:      "thing",
				Kind:       name,
				Plugin:     kind.Plugin,
				Implements: face,
				Title:      title,
			})
			continue
		}
		if !above.Known {
			continue
		}
		state := OverrideStateOf(above.Rows, name, makes, PlaceActionFlags{})
		out = append(out, Offer{
			Makes:      "thing",
			Kind:       name,
			Plugin:     kind.Plugin,
			Implements: face,
			Title:      title,
			Overrides:  state.Overrides,
			Overriding: state.InEffect != nil,
		})
	}
	return out
}

// AddOffersOf partitions and filters offers by query and recommended kind order.
// When interfaceTitle is non-nil, interfaces implemented by >1 non-recommended thing kind
// group into a single interface row (and also expand into matching individual rows when query has words).
func AddOffersOf(
	offers []Offer,
	recommended []string,
	query string,
	interfaceTitle func(name string) string,
) Offered {
	words := things.WordsOf(query)

	type keyedOffer struct {
		offer Offer
		key   string
	}
	sortedKeyed := make([]keyedOffer, len(offers))
	for i, o := range offers {
		sortedKeyed[i] = keyedOffer{offer: o, key: things.FoldName(o.Title)}
	}
	slices.SortStableFunc(sortedKeyed, func(a, b keyedOffer) int {
		return strings.Compare(a.key, b.key)
	})
	sorted := make([]Offer, len(sortedKeyed))
	for i, ko := range sortedKeyed {
		sorted[i] = ko.offer
	}

	var matching []Offer
	byKind := make(map[string]Offer)
	for _, o := range sorted {
		if things.Matches(o.Title, words) {
			matching = append(matching, o)
			byKind[o.Kind] = o
		}
	}

	inRecommended := make(map[string]struct{})
	var recOffers []Offer
	for _, kind := range recommended {
		if o, ok := byKind[kind]; ok {
			inRecommended[kind] = struct{}{}
			recOffers = append(recOffers, o)
		}
	}

	var shown []Offer
	for _, o := range matching {
		if _, rec := inRecommended[o.Kind]; !rec {
			shown = append(shown, o)
		}
	}

	type keyedChoice struct {
		choice ThingChoice
		key    string
	}
	byInterface := make(map[string][]Offer)
	var thingChoices []keyedChoice
	if interfaceTitle != nil {
		var ifaceOrder []string
		for _, o := range sorted {
			if o.Makes == "thing" && o.Implements != "" {
				if _, rec := inRecommended[o.Kind]; !rec {
					if _, seen := byInterface[o.Implements]; !seen {
						ifaceOrder = append(ifaceOrder, o.Implements)
					}
					byInterface[o.Implements] = append(byInterface[o.Implements], o)
				}
			}
		}
		for _, ifaceName := range ifaceOrder {
			group := byInterface[ifaceName]
			title := interfaceTitle(ifaceName)
			if len(group) > 1 && things.Matches(title, words) {
				thingChoices = append(thingChoices, keyedChoice{
					choice: ThingChoice{
						Kind:   "interface",
						Name:   ifaceName,
						Title:  title,
						Offers: group,
					},
					key: things.FoldName(title),
				})
			}
		}
	}

	var places []Offer
	for _, o := range shown {
		if o.Makes == "workspace" {
			places = append(places, o)
			continue
		}
		grouped := len(byInterface[o.Implements]) > 1
		if len(words) > 0 || !grouped {
			cp := o
			thingChoices = append(thingChoices, keyedChoice{
				choice: ThingChoice{Kind: "offer", Offer: &cp},
				key:    things.FoldName(o.Title),
			})
		}
	}

	slices.SortStableFunc(thingChoices, func(a, b keyedChoice) int {
		return strings.Compare(a.key, b.key)
	})
	finalThings := make([]ThingChoice, len(thingChoices))
	for i, kc := range thingChoices {
		finalThings[i] = kc.choice
	}

	return Offered{
		Recommended: recOffers,
		Places:      places,
		Things:      finalThings,
	}
}
