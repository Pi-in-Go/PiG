package coding

import "slices"

// Upstream apps/p4/plugins/coding/app-route.ts: the coding app's piece of the
// address:
// - none: main area by the focus, hosted view gets every segment
// - `~settings`: focus's Settings face, nothing after it
// - `~new/<workspace>`: start screen with Where preset to that workspace
// - `~plugins`: owner's Plugins page, nothing after it
// - `~side/<part>/...`: session area's focused side entry + its own piece
// - `~thing/<thing>/...`: session area's focused thing + its own piece
// - `~c/<conversation>` (optionally followed by `~side/...` or `~thing/...`):
//   subagent conversation's area.
// Anything malformed returns ok=false.

// RouteKind identifies which view the coding app's main area shows.
type RouteKind string

const (
	RouteMain         RouteKind = "main"
	RouteSettings     RouteKind = "settings"
	RouteStart        RouteKind = "start"
	RoutePlugins      RouteKind = "plugins"
	RouteSide         RouteKind = "side"
	RouteThing        RouteKind = "thing"
	RouteConversation RouteKind = "conversation"
)

const (
	settingsSegment     = "~settings"
	sideSegment         = "~side"
	thingSegment        = "~thing"
	conversationSegment = "~c"
	startSegment        = "~new"
	pluginsSegment      = "~plugins"
)

// CodingRoute is what the app's main area shows for its focus.
// Conversation is "" for the main conversation (upstream `null`), or a decimal
// ConversationKey string for a subagent's conversation.
type CodingRoute struct {
	Kind         RouteKind
	Place        string // RouteStart
	Part         string // RouteSide
	Thing        string // RouteThing
	Conversation string // RouteSide, RouteThing ("" = main), RouteConversation (non-empty)
}

var (
	// MainRoute is the main area by the focus.
	MainRoute = CodingRoute{Kind: RouteMain}
	// SettingsRoute is the focused place's or thing's Settings face.
	SettingsRoute = CodingRoute{Kind: RouteSettings}
	// PluginsRoute is the owner's Plugins page.
	PluginsRoute = CodingRoute{Kind: RoutePlugins}
)

// ParsedCodingRoute is the result of ParseCodingRoute: the matched route and
// the inner segments belonging to the hosted view.
type ParsedCodingRoute struct {
	Value CodingRoute
	Inner []string
}

// IsValidConversationKey validates upstream ConversationKey (`max: 20, pattern: "^[1-9][0-9]*$"`).
func IsValidConversationKey(s string) bool {
	if len(s) == 0 || len(s) > 20 {
		return false
	}
	if s[0] < '1' || s[0] > '9' {
		return false
	}
	for i := 1; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// ParseCodingRoute parses the coding app's address piece.
// Returns (parsed, true) on success, or (zero, false) when malformed.
func ParseCodingRoute(segments []string) (ParsedCodingRoute, bool) {
	if len(segments) == 0 {
		return ParsedCodingRoute{Value: MainRoute, Inner: []string{}}, true
	}
	first := segments[0]
	switch first {
	case settingsSegment:
		if len(segments) != 1 {
			return ParsedCodingRoute{}, false
		}
		return ParsedCodingRoute{Value: SettingsRoute, Inner: []string{}}, true
	case pluginsSegment:
		if len(segments) != 1 {
			return ParsedCodingRoute{}, false
		}
		return ParsedCodingRoute{Value: PluginsRoute, Inner: []string{}}, true
	case startSegment:
		if len(segments) != 2 {
			return ParsedCodingRoute{}, false
		}
		return ParsedCodingRoute{
			Value: CodingRoute{Kind: RouteStart, Place: segments[1]},
			Inner: []string{},
		}, true
	case conversationSegment:
		if len(segments) < 2 || !IsValidConversationKey(segments[1]) {
			return ParsedCodingRoute{}, false
		}
		conv := segments[1]
		inner := segments[2:]
		if len(inner) == 0 {
			return ParsedCodingRoute{
				Value: CodingRoute{Kind: RouteConversation, Conversation: conv},
				Inner: []string{},
			}, true
		}
		return parseAreaView(inner, conv)
	case thingSegment, sideSegment:
		return parseAreaView(segments, "")
	default:
		return ParsedCodingRoute{Value: MainRoute, Inner: slices.Clone(segments)}, true
	}
}

func parseAreaView(segments []string, conversation string) (ParsedCodingRoute, bool) {
	if len(segments) < 2 || segments[1] == "" {
		return ParsedCodingRoute{}, false
	}
	first, part := segments[0], segments[1]
	inner := slices.Clone(segments[2:])
	if inner == nil {
		inner = []string{}
	}
	switch first {
	case thingSegment:
		return ParsedCodingRoute{
			Value: CodingRoute{Kind: RouteThing, Thing: part, Conversation: conversation},
			Inner: inner,
		}, true
	case sideSegment:
		return ParsedCodingRoute{
			Value: CodingRoute{Kind: RouteSide, Part: part, Conversation: conversation},
			Inner: inner,
		}, true
	default:
		return ParsedCodingRoute{}, false
	}
}

// FormatCodingRoute formats a CodingRoute back into address segments.
func FormatCodingRoute(value CodingRoute) []string {
	switch value.Kind {
	case RouteMain:
		return []string{}
	case RouteSettings:
		return []string{settingsSegment}
	case RouteStart:
		return []string{startSegment, value.Place}
	case RoutePlugins:
		return []string{pluginsSegment}
	case RouteSide:
		return append(conversationPrefix(value.Conversation), sideSegment, value.Part)
	case RouteThing:
		return append(conversationPrefix(value.Conversation), thingSegment, value.Thing)
	case RouteConversation:
		return conversationPrefix(value.Conversation)
	default:
		return []string{}
	}
}

func conversationPrefix(conversation string) []string {
	if conversation == "" {
		return []string{}
	}
	return []string{conversationSegment, conversation}
}
