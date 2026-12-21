package hostbridge

// HostEvent represents an event delivered to a host's handshake state machine:
// a page message (`kind: "page"`), a navigation commit (`kind: "commit"`, apps only), or a change
// of the host's values (`kind: "values-changed"`).
// Upstream: apps/p4/plugins/host-bridge/spec/reference-host.ts (`HostEvent`).
type HostEvent struct {
	Kind    string `json:"kind"`
	Message any    `json:"message,omitempty"`
}

// HostSend represents a message the host sends to the page, by kind ("hello" or "values") and sequence.
// Upstream: apps/p4/plugins/host-bridge/spec/reference-host.ts (`HostSend`).
type HostSend struct {
	Kind     string `json:"kind"`
	Sequence int64  `json:"sequence"`
}

// ReferenceHost implements the core host-bridge v1 handshake rules: cover state, signed-out state,
// and monotonically increasing sequence numbers.
// Upstream: apps/p4/plugins/host-bridge/spec/reference-host.ts (`ReferenceHost`).
type ReferenceHost struct {
	// Covered reports whether the page is currently covered.
	Covered bool
	// SignedOut reports whether the page declared no sign-in (`signedOut`, capability `signIn`)
	// at or above the latest `hello` sequence.
	SignedOut bool

	hasAsked  bool
	asked     int64
	hasLatest bool
	latest    int64
	sequence  int64
}

// NewReferenceHost creates a ReferenceHost in its initial state (covered, not signed out, sequence 0).
func NewReferenceHost() *ReferenceHost {
	return &ReferenceHost{
		Covered: true,
	}
}

// Take processes event and returns the ordered list of messages the host sends in response.
// Upstream: apps/p4/plugins/host-bridge/spec/reference-host.ts (`ReferenceHost.take`).
func (h *ReferenceHost) Take(event HostEvent) []HostSend {
	if h.SignedOut {
		return []HostSend{}
	}
	switch event.Kind {
	case "commit":
		return []HostSend{h.hello()}
	case "values-changed":
		h.sequence++
		return []HostSend{{Kind: "values", Sequence: h.sequence}}
	case "page":
		return h.page(event.Message)
	default:
		return []HostSend{}
	}
}

func (h *ReferenceHost) page(message any) []HostSend {
	reading := ReadPageMessage(message)
	switch reading.Kind {
	case ReadingForeign:
		h.left()
		return []HostSend{}
	case ReadingIgnore, ReadingReport:
		return []HostSend{}
	case ReadingTake:
	}

	switch reading.Message.Kind {
	case "hello":
		return []HostSend{h.hello()}
	case "ready":
		if h.hasAsked && reading.Message.Sequence >= h.asked {
			h.Covered = false
			h.hasAsked = false
			h.asked = 0
		}
		return []HostSend{}
	case "signedOut":
		if h.hasLatest && reading.Message.Sequence >= h.latest {
			h.SignedOut = true
			h.Covered = true
		}
		return []HostSend{}
	case "bye":
		h.left()
		return []HostSend{}
	case "appearance", "pointer", "route", "drag", "download":
		return []HostSend{}
	default:
		return []HostSend{}
	}
}

func (h *ReferenceHost) hello() HostSend {
	h.Covered = true
	h.sequence++
	h.hasAsked = true
	h.asked = h.sequence
	h.hasLatest = true
	h.latest = h.sequence
	return HostSend{Kind: "hello", Sequence: h.sequence}
}

func (h *ReferenceHost) left() {
	h.Covered = true
	h.hasAsked = false
	h.asked = 0
	h.hasLatest = false
	h.latest = 0
}
