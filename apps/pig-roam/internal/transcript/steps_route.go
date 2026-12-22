package transcript

// The steps view's piece of the address (apps/p4/plugins/transcript/steps-route.ts):
// <conversation>/<run>[/<step>]: the conversation key, the run by its first step's id, and the step opened in it.
// No segments represent the view without a run.

// StepsSpot identifies a run of a conversation's work in the steps view, and optionally the opened step.
type StepsSpot struct {
	Conversation string
	Run          string
	Step         string
}

// ParsedStepsRoute is the result of parsing the steps view's route segments.
type ParsedStepsRoute struct {
	Value *StepsSpot
	Inner []string
}

// StepsRouteShape provides Parse and Format matching upstream's stepsRoute RouteShape.
type StepsRouteShape struct{}

// StepsRoute is the steps view's route shape: a run and its opened step, or none.
var StepsRoute StepsRouteShape

// Parse parses segments of the form <conversation>/<run>[/<step>], or an empty slice for no run.
// Returns (parsed, true) on match, or (zero, false) when refused.
func (StepsRouteShape) Parse(segments []string) (ParsedStepsRoute, bool) {
	return ParseStepsRoute(segments)
}

// Format formats spot back into address segments.
func (StepsRouteShape) Format(spot *StepsSpot) []string {
	return FormatStepsRoute(spot)
}

// ParseStepsRoute parses segments of the form <conversation>/<run>[/<step>], or empty for no run.
func ParseStepsRoute(segments []string) (ParsedStepsRoute, bool) {
	if len(segments) == 0 {
		return ParsedStepsRoute{Value: nil, Inner: []string{}}, true
	}
	if len(segments) < 2 || len(segments) > 3 {
		return ParsedStepsRoute{}, false
	}
	conversation := segments[0]
	run := segments[1]
	if !stepsRouteValidConversationKey(conversation) || run == "" {
		return ParsedStepsRoute{}, false
	}
	spot := &StepsSpot{
		Conversation: conversation,
		Run:          run,
	}
	if len(segments) == 3 {
		if segments[2] == "" {
			return ParsedStepsRoute{}, false
		}
		spot.Step = segments[2]
	}
	return ParsedStepsRoute{Value: spot, Inner: []string{}}, true
}

// FormatStepsRoute formats spot into route segments: [] for nil, [conversation, run], or [conversation, run, step].
func FormatStepsRoute(spot *StepsSpot) []string {
	if spot == nil {
		return []string{}
	}
	if spot.Step == "" {
		return []string{spot.Conversation, spot.Run}
	}
	return []string{spot.Conversation, spot.Run, spot.Step}
}

// stepsRouteValidConversationKey validates ConversationKey: ^[1-9][0-9]*$, max length 20.
func stepsRouteValidConversationKey(s string) bool {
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
