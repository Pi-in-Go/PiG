package hostbridge

import "strings"

// Expect is the expected trust-boundary outcome for a conformance message case.
// Upstream: apps/p4/plugins/host-bridge/spec/conformance.ts (`Expect`).
type Expect = ReadingKind

// MessageCase pairs a raw message payload with its expected trust-boundary ReadingKind.
// Upstream: apps/p4/plugins/host-bridge/spec/conformance.ts (`MessageCase`).
type MessageCase struct {
	Name    string `json:"name"`
	Message any    `json:"message"`
	Expect  Expect `json:"expect"`
}

// RouteKeyCase pairs a route key string with whether it belongs to the page's own origin.
// Upstream: apps/p4/plugins/host-bridge/spec/conformance.ts (`ROUTE_KEYS`).
type RouteKeyCase struct {
	Key string `json:"key"`
	Own bool   `json:"own"`
}

// TraceStep is one step in a host handshake conformance trace.
// Upstream: apps/p4/plugins/host-bridge/spec/conformance.ts (`TraceStep`).
type TraceStep struct {
	Event     HostEvent  `json:"event"`
	Covered   bool       `json:"covered"`
	SignedOut bool       `json:"signedOut"`
	Sends     []HostSend `json:"sends"`
}

// Trace is a sequence of HostEvents and expected ReferenceHost states from a fresh host start.
// Upstream: apps/p4/plugins/host-bridge/spec/conformance.ts (`Trace`).
type Trace struct {
	Name  string      `json:"name"`
	Hosts string      `json:"hosts"` // "any" or "app"
	Steps []TraceStep `json:"steps"`
}

// WindowTraceStep is one step in a desktop app window state-machine trace.
// Upstream: apps/p4/plugins/host-bridge/spec/conformance.ts (`WindowTraceStep`).
type WindowTraceStep struct {
	Event   WindowEvent    `json:"event"`
	View    WindowView     `json:"view"`
	Effects []WindowEffect `json:"effects"`
}

// WindowTrace is a sequence of WindowEvents and expected ReferenceWindow snapshots from opening.
// Upstream: apps/p4/plugins/host-bridge/spec/conformance.ts (`WindowTrace`).
type WindowTrace struct {
	Name  string            `json:"name"`
	Apps  string            `json:"apps"` // "both", "windows", or "mac"
	Route string            `json:"route,omitempty"`
	Steps []WindowTraceStep `json:"steps"`
}

// ConformanceSpec is the complete ERNDL-1474 conformance document emitted as `conformance.json`.
// Upstream: apps/p4/plugins/host-bridge/spec/fixture/build.ts (`conformance`).
type ConformanceSpec struct {
	Spec         string         `json:"spec"`
	Version      int            `json:"version"`
	HostMessages []MessageCase  `json:"hostMessages"`
	PageMessages []MessageCase  `json:"pageMessages"`
	RouteKeys    []RouteKeyCase `json:"routeKeys"`
	Traces       []Trace        `json:"traces"`
	WindowTraces []WindowTrace  `json:"windowTraces"`
}

// SpecID is the specification identifier embedded in conformance.json.
const SpecID = "ERNDL-1474"

// PastMaxSequence is 2^53, the first integer past MaxSequence (2^53 - 1).
const PastMaxSequence int64 = 1 << 53

// wtf8HighSurrogate is the WTF-8 encoding of lone surrogate U+D800.
const wtf8HighSurrogate = "\xed\xa0\x80"

func conformanceValues() map[string]any {
	return map[string]any{
		"insets":       map[string]any{"top": 52, "right": 0, "bottom": 0, "left": 0},
		"titlebarArea": map[string]any{"x": 80, "y": 0, "width": 920, "height": 52},
		"regions": []any{
			map[string]any{"id": "window-controls", "x": 19, "y": 19, "width": 52, "height": 14},
		},
	}
}

func cloneValuesWith(overrides map[string]any) map[string]any {
	v := conformanceValues()
	for k, val := range overrides {
		v[k] = val
	}
	return v
}

// HostMessages returns the full conformance suite of host->page messages.
// Upstream: apps/p4/plugins/host-bridge/spec/conformance.ts (`HOST_MESSAGES`).
func HostMessages() []MessageCase {
	seventeenRegions := make([]any, 17)
	for i := range seventeenRegions {
		seventeenRegions[i] = map[string]any{
			"id":     "r" + itoa(i),
			"x":      19,
			"y":      19,
			"width":  52,
			"height": 14,
		}
	}
	return []MessageCase{
		{
			Name: "hello, the apps' capability",
			Message: map[string]any{
				"kind": "hello", "version": 1, "sequence": 1,
				"values": conformanceValues(), "capabilities": []any{"pointer"},
			},
			Expect: ReadingTake,
		},
		{
			Name: "hello naming a capability the page does not know",
			Message: map[string]any{
				"kind": "hello", "version": 1, "sequence": 1,
				"values": conformanceValues(), "capabilities": []any{"route", "future"},
			},
			Expect: ReadingTake,
		},
		{
			Name: "hello with a link base and no capability",
			Message: map[string]any{
				"kind": "hello", "version": 1, "sequence": 3,
				"values":       cloneValuesWith(map[string]any{"linkBase": "https://radius.example/pi/acme/p1"}),
				"capabilities": []any{},
			},
			Expect: ReadingTake,
		},
		{
			Name:    "values",
			Message: map[string]any{"kind": "values", "version": 1, "sequence": 2, "values": conformanceValues()},
			Expect:  ReadingTake,
		},
		{
			Name:    "values numbered 2^53 - 1",
			Message: map[string]any{"kind": "values", "version": 1, "sequence": MaxSequence, "values": conformanceValues()},
			Expect:  ReadingTake,
		},
		{
			Name:    "pointer at a point",
			Message: map[string]any{"kind": "pointer", "version": 1, "ask": 1, "at": map[string]any{"x": 10, "y": 20}},
			Expect:  ReadingTake,
		},
		{
			Name:    "pointer gone",
			Message: map[string]any{"kind": "pointer", "version": 1, "ask": 2, "at": nil},
			Expect:  ReadingTake,
		},
		{
			Name:    "navigate, a new entry",
			Message: map[string]any{"kind": "navigate", "version": 1, "key": "/s/1?tab=a", "entry": "push"},
			Expect:  ReadingTake,
		},
		{
			Name:    "navigate, the current entry",
			Message: map[string]any{"kind": "navigate", "version": 1, "key": "/", "entry": "replace"},
			Expect:  ReadingTake,
		},
		{
			Name:    "the earlier form's show",
			Message: map[string]any{"kind": "show", "version": 1, "sequence": 1, "safeAreas": conformanceValues()},
			Expect:  ReadingIgnore,
		},
		{
			Name:    "the earlier form's safe-areas",
			Message: map[string]any{"kind": "safe-areas", "version": 1, "sequence": 1, "safeAreas": conformanceValues()},
			Expect:  ReadingIgnore,
		},
		{
			Name:    "a kind the page does not know",
			Message: map[string]any{"kind": "future", "version": 1},
			Expect:  ReadingIgnore,
		},
		{
			Name: "hello in another version",
			Message: map[string]any{
				"kind": "hello", "version": 2, "sequence": 1,
				"values": conformanceValues(), "capabilities": []any{},
			},
			Expect: ReadingIgnore,
		},
		{
			Name:    "no version",
			Message: map[string]any{"kind": "values", "sequence": 1, "values": conformanceValues()},
			Expect:  ReadingIgnore,
		},
		{
			Name:    "a version as text",
			Message: map[string]any{"kind": "values", "version": "1", "sequence": 1, "values": conformanceValues()},
			Expect:  ReadingIgnore,
		},
		{
			Name:    "not an object",
			Message: "hello",
			Expect:  ReadingIgnore,
		},
		{
			Name:    "null",
			Message: nil,
			Expect:  ReadingIgnore,
		},
		{
			Name:    "hello without capabilities",
			Message: map[string]any{"kind": "hello", "version": 1, "sequence": 1, "values": conformanceValues()},
			Expect:  ReadingReport,
		},
		{
			Name: "hello with a field more",
			Message: map[string]any{
				"kind": "hello", "version": 1, "sequence": 1,
				"values": conformanceValues(), "capabilities": []any{}, "extra": true,
			},
			Expect: ReadingReport,
		},
		{
			Name: "values with a negative length",
			Message: map[string]any{
				"kind": "values", "version": 1, "sequence": 2,
				"values": cloneValuesWith(map[string]any{
					"insets": map[string]any{"top": -1, "right": 0, "bottom": 0, "left": 0},
				}),
			},
			Expect: ReadingReport,
		},
		{
			Name: "values with a length past 100,000",
			Message: map[string]any{
				"kind": "values", "version": 1, "sequence": 2,
				"values": cloneValuesWith(map[string]any{
					"titlebarArea": map[string]any{"x": 80, "y": 0, "width": 100_001, "height": 52},
				}),
			},
			Expect: ReadingReport,
		},
		{
			Name: "values with 17 regions",
			Message: map[string]any{
				"kind": "values", "version": 1, "sequence": 2,
				"values": cloneValuesWith(map[string]any{"regions": seventeenRegions}),
			},
			Expect: ReadingReport,
		},
		{
			Name: "values with an empty link base",
			Message: map[string]any{
				"kind": "values", "version": 1, "sequence": 2,
				"values": cloneValuesWith(map[string]any{"linkBase": ""}),
			},
			Expect: ReadingReport,
		},
		{
			Name:    "values numbered 2^53",
			Message: map[string]any{"kind": "values", "version": 1, "sequence": PastMaxSequence, "values": conformanceValues()},
			Expect:  ReadingReport,
		},
		{
			Name:    "hello numbered 0",
			Message: map[string]any{"kind": "hello", "version": 1, "sequence": 0, "values": conformanceValues(), "capabilities": []any{}},
			Expect:  ReadingReport,
		},
		{
			Name:    "values numbered 0",
			Message: map[string]any{"kind": "values", "version": 1, "sequence": 0, "values": conformanceValues()},
			Expect:  ReadingReport,
		},
		{
			Name:    "pointer asked 0",
			Message: map[string]any{"kind": "pointer", "version": 1, "ask": 0, "at": nil},
			Expect:  ReadingReport,
		},
		{
			Name:    "values numbered 1.5",
			Message: map[string]any{"kind": "values", "version": 1, "sequence": 1.5, "values": conformanceValues()},
			Expect:  ReadingReport,
		},
		{
			Name:    "navigate with another entry",
			Message: map[string]any{"kind": "navigate", "version": 1, "key": "/", "entry": "back"},
			Expect:  ReadingReport,
		},
		{
			Name:    "pointer without a number",
			Message: map[string]any{"kind": "pointer", "version": 1, "at": nil},
			Expect:  ReadingReport,
		},
		{
			Name:    "download",
			Message: map[string]any{"kind": "download", "version": 1, "ask": 1, "file": "1.1"},
			Expect:  ReadingTake,
		},
		{
			Name:    "download without a file",
			Message: map[string]any{"kind": "download", "version": 1, "ask": 1},
			Expect:  ReadingReport,
		},
		{
			Name:    "over the page",
			Message: map[string]any{"kind": "over", "version": 1, "at": map[string]any{"x": 120, "y": 300.5}},
			Expect:  ReadingTake,
		},
		{
			Name:    "over: it left",
			Message: map[string]any{"kind": "over", "version": 1, "at": nil},
			Expect:  ReadingTake,
		},
		{
			Name:    "over without a point",
			Message: map[string]any{"kind": "over", "version": 1},
			Expect:  ReadingReport,
		},
		{
			Name:    "drop",
			Message: map[string]any{"kind": "drop", "version": 1, "at": map[string]any{"x": 120, "y": 300}},
			Expect:  ReadingTake,
		},
		{
			Name:    "drop nowhere",
			Message: map[string]any{"kind": "drop", "version": 1, "at": nil},
			Expect:  ReadingReport,
		},
		{
			Name:    "download of an empty file id",
			Message: map[string]any{"kind": "download", "version": 1, "ask": 1, "file": ""},
			Expect:  ReadingReport,
		},
	}
}

// PageMessages returns the full conformance suite of page->host messages.
// Upstream: apps/p4/plugins/host-bridge/spec/conformance.ts (`PAGE_MESSAGES`).
func PageMessages() []MessageCase {
	return []MessageCase{
		{Name: "hello", Message: map[string]any{"kind": "hello", "version": 1, "appearance": "system"}, Expect: ReadingTake},
		{Name: "hello, dark", Message: map[string]any{"kind": "hello", "version": 1, "appearance": "dark"}, Expect: ReadingTake},
		{Name: "ready", Message: map[string]any{"kind": "ready", "version": 1, "sequence": 3}, Expect: ReadingTake},
		{Name: "ready numbered 2^53 - 1", Message: map[string]any{"kind": "ready", "version": 1, "sequence": MaxSequence}, Expect: ReadingTake},
		{Name: "appearance", Message: map[string]any{"kind": "appearance", "version": 1, "preference": "light"}, Expect: ReadingTake},
		{Name: "bye", Message: map[string]any{"kind": "bye", "version": 1}, Expect: ReadingTake},
		{
			Name:    "pointer, no control",
			Message: map[string]any{"kind": "pointer", "version": 1, "sequence": 1, "ask": 4, "control": nil},
			Expect:  ReadingTake,
		},
		{
			Name: "pointer, a control",
			Message: map[string]any{
				"kind": "pointer", "version": 1, "sequence": 1, "ask": 4,
				"control": map[string]any{"x": 80, "y": 4, "width": 32.5, "height": 32},
			},
			Expect: ReadingTake,
		},
		{
			Name:    "route, a new entry",
			Message: map[string]any{"kind": "route", "version": 1, "key": "/s/1?tab=a", "title": "A session", "entry": "push"},
			Expect:  ReadingTake,
		},
		{
			Name:    "route, no new entry",
			Message: map[string]any{"kind": "route", "version": 1, "key": "/", "title": "", "entry": "replace"},
			Expect:  ReadingTake,
		},
		{
			Name:    "route without its entry",
			Message: map[string]any{"kind": "route", "version": 1, "key": "/", "title": ""},
			Expect:  ReadingReport,
		},
		{Name: "signed out", Message: map[string]any{"kind": "signedOut", "version": 1, "sequence": 3}, Expect: ReadingTake},
		{
			Name:    "signed out with a field more",
			Message: map[string]any{"kind": "signedOut", "version": 1, "sequence": 3, "why": "x"},
			Expect:  ReadingReport,
		},
		{Name: "signed out in another version", Message: map[string]any{"kind": "signedOut", "version": 2, "sequence": 3}, Expect: ReadingIgnore},
		{Name: "signed out without a number", Message: map[string]any{"kind": "signedOut", "version": 1}, Expect: ReadingReport},
		{Name: "signed out numbered 0", Message: map[string]any{"kind": "signedOut", "version": 1, "sequence": 0}, Expect: ReadingReport},
		{Name: "signed out numbered 2^53", Message: map[string]any{"kind": "signedOut", "version": 1, "sequence": PastMaxSequence}, Expect: ReadingReport},
		{Name: "hello in another version", Message: map[string]any{"kind": "hello", "version": 2}, Expect: ReadingForeign},
		{
			Name:    "hello in another version, whatever it holds",
			Message: map[string]any{"kind": "hello", "version": 7, "appearance": "sepia", "more": []any{1}},
			Expect:  ReadingForeign,
		},
		{Name: "ready in another version", Message: map[string]any{"kind": "ready", "version": 2, "sequence": 1}, Expect: ReadingIgnore},
		{
			Name:    "the earlier form's controls",
			Message: map[string]any{"kind": "controls", "version": 1, "sequence": 1, "controls": []any{}},
			Expect:  ReadingIgnore,
		},
		{Name: "a kind the host does not know", Message: map[string]any{"kind": "future", "version": 1}, Expect: ReadingIgnore},
		{Name: "no version", Message: map[string]any{"kind": "bye"}, Expect: ReadingIgnore},
		{Name: "hello without its appearance", Message: map[string]any{"kind": "hello", "version": 1}, Expect: ReadingReport},
		{
			Name:    "hello with another appearance",
			Message: map[string]any{"kind": "hello", "version": 1, "appearance": "blue"},
			Expect:  ReadingReport,
		},
		{Name: "ready numbered 0", Message: map[string]any{"kind": "ready", "version": 1, "sequence": 0}, Expect: ReadingReport},
		{Name: "ready numbered 2^53", Message: map[string]any{"kind": "ready", "version": 1, "sequence": PastMaxSequence}, Expect: ReadingReport},
		{Name: "ready without a number", Message: map[string]any{"kind": "ready", "version": 1}, Expect: ReadingReport},
		{Name: "bye with a field more", Message: map[string]any{"kind": "bye", "version": 1, "reason": "x"}, Expect: ReadingReport},
		{
			Name:    "route with a title of 257 characters",
			Message: map[string]any{"kind": "route", "version": 1, "key": "/", "title": strings.Repeat("t", 257), "entry": "replace"},
			Expect:  ReadingReport,
		},
		{
			Name:    "route with a title of 256 supplementary characters",
			Message: map[string]any{"kind": "route", "version": 1, "key": "/", "title": strings.Repeat("\U0001F600", 256), "entry": "replace"},
			Expect:  ReadingTake,
		},
		{
			Name:    "route with a title of 257 supplementary characters",
			Message: map[string]any{"kind": "route", "version": 1, "key": "/", "title": strings.Repeat("\U0001F600", 257), "entry": "replace"},
			Expect:  ReadingReport,
		},
		{
			Name:    "route with a title of 256 lone surrogates",
			Message: map[string]any{"kind": "route", "version": 1, "key": "/", "title": strings.Repeat(wtf8HighSurrogate, 256), "entry": "replace"},
			Expect:  ReadingTake,
		},
		{
			Name:    "route with an empty key",
			Message: map[string]any{"kind": "route", "version": 1, "key": "", "title": "", "entry": "push"},
			Expect:  ReadingReport,
		},
		{
			Name: "pointer with a control of a negative length",
			Message: map[string]any{
				"kind": "pointer", "version": 1, "sequence": 1, "ask": 4,
				"control": map[string]any{"x": 0, "y": 0, "width": -1, "height": 1},
			},
			Expect: ReadingReport,
		},
		{
			Name: "drag of two files",
			Message: map[string]any{
				"kind": "drag", "version": 1,
				"files": []any{
					map[string]any{"file": "1.1", "name": "notes.md"},
					map[string]any{"file": "1.2", "name": "会議\u3000メモ.md"},
				},
			},
			Expect: ReadingTake,
		},
		{
			Name: "drag of a name of 255 supplementary characters",
			Message: map[string]any{
				"kind": "drag", "version": 1,
				"files": []any{
					map[string]any{"file": "1.1", "name": strings.Repeat("\U0001F600", 255)},
				},
			},
			Expect: ReadingTake,
		},
		{
			Name:    "drag of no file",
			Message: map[string]any{"kind": "drag", "version": 1, "files": []any{}},
			Expect:  ReadingReport,
		},
		{
			Name: "drag of 101 files",
			Message: func() map[string]any {
				files := make([]any, 101)
				for i := range files {
					files[i] = map[string]any{"file": "1." + itoa(i+1), "name": "f" + itoa(i)}
				}
				return map[string]any{"kind": "drag", "version": 1, "files": files}
			}(),
			Expect: ReadingReport,
		},
		{
			Name: "drag of a name with a slash",
			Message: map[string]any{
				"kind": "drag", "version": 1,
				"files": []any{map[string]any{"file": "1.1", "name": "../evil"}},
			},
			Expect: ReadingReport,
		},
		{
			Name: "drag of the name ..",
			Message: map[string]any{
				"kind": "drag", "version": 1,
				"files": []any{map[string]any{"file": "1.1", "name": ".."}},
			},
			Expect: ReadingReport,
		},
		{
			Name: "drag of the name .",
			Message: map[string]any{
				"kind": "drag", "version": 1,
				"files": []any{map[string]any{"file": "1.1", "name": "."}},
			},
			Expect: ReadingReport,
		},
		{
			Name: "drag of a name with a NUL",
			Message: map[string]any{
				"kind": "drag", "version": 1,
				"files": []any{map[string]any{"file": "1.1", "name": "a\x00b"}},
			},
			Expect: ReadingReport,
		},
		{
			Name: "drag of a name of 256 characters",
			Message: map[string]any{
				"kind": "drag", "version": 1,
				"files": []any{map[string]any{"file": "1.1", "name": strings.Repeat("n", 256)}},
			},
			Expect: ReadingReport,
		},
		{
			Name: "drag of a file id of 65 characters",
			Message: map[string]any{
				"kind": "drag", "version": 1,
				"files": []any{map[string]any{"file": strings.Repeat("f", 65), "name": "a"}},
			},
			Expect: ReadingReport,
		},
		{
			Name: "drag of a file with a field more",
			Message: map[string]any{
				"kind": "drag", "version": 1,
				"files": []any{map[string]any{"file": "1.1", "name": "a", "size": 3}},
			},
			Expect: ReadingReport,
		},
		{
			Name:    "download, an address",
			Message: map[string]any{"kind": "download", "version": 1, "ask": 2, "url": "http://127.0.0.1:4000/x/pi.files/download/w/m/a?s=1"},
			Expect:  ReadingTake,
		},
		{
			Name:    "download, none",
			Message: map[string]any{"kind": "download", "version": 1, "ask": 2, "url": nil},
			Expect:  ReadingTake,
		},
		{
			Name:    "download of an empty address",
			Message: map[string]any{"kind": "download", "version": 1, "ask": 2, "url": ""},
			Expect:  ReadingReport,
		},
		{
			Name:    "download without a number",
			Message: map[string]any{"kind": "download", "version": 1, "url": nil},
			Expect:  ReadingReport,
		},
	}
}

// RouteKeys returns the full conformance suite of route key checks.
// Upstream: apps/p4/plugins/host-bridge/spec/conformance.ts (`ROUTE_KEYS`).
func RouteKeys() []RouteKeyCase {
	return []RouteKeyCase{
		{Key: "/", Own: true},
		{Key: "/s/123/c/2", Own: true},
		{Key: "/a?scope=open&scope=assigned", Own: true},
		{Key: "/a?next=../b", Own: true},
		{Key: "/%E2%9C%93", Own: true},
		{Key: "/" + strings.Repeat("x", 2_047), Own: true},
		{Key: "/" + strings.Repeat("x", 2_048), Own: false},
		{Key: "a/b", Own: false},
		{Key: "//evil.example/a", Own: false},
		{Key: `/a\b`, Own: false},
		{Key: "/a%5Cb", Own: false},
		{Key: "/a#top", Own: false},
		{Key: "/a\x01", Own: false},
		{Key: "/a\x7f", Own: false},
		{Key: "/a/../b", Own: false},
		{Key: "/a/./b", Own: false},
		{Key: "/a/%2e%2e/b", Own: false},
		{Key: "/a/%2E/b", Own: false},
		{Key: "/%zz", Own: false},
	}
}

func pageEvt(fields map[string]any) HostEvent {
	msg := map[string]any{"version": 1}
	for k, v := range fields {
		msg[k] = v
	}
	return HostEvent{Kind: "page", Message: msg}
}

func hostStep(event HostEvent, covered bool, sends ...HostSend) TraceStep {
	if sends == nil {
		sends = []HostSend{}
	}
	return TraceStep{Event: event, Covered: covered, SignedOut: false, Sends: sends}
}

func outStep(event HostEvent, sends ...HostSend) TraceStep {
	if sends == nil {
		sends = []HostSend{}
	}
	return TraceStep{Event: event, Covered: true, SignedOut: true, Sends: sends}
}

func readyEvt(seq int64) HostEvent { return pageEvt(map[string]any{"kind": "ready", "sequence": seq}) }
func signedOutEvt(seq int64) HostEvent {
	return pageEvt(map[string]any{"kind": "signedOut", "sequence": seq})
}
func helloSend(seq int64) HostSend  { return HostSend{Kind: "hello", Sequence: seq} }
func valuesSend(seq int64) HostSend { return HostSend{Kind: "values", Sequence: seq} }

// Traces returns all 21 host handshake conformance traces.
// Upstream: apps/p4/plugins/host-bridge/spec/conformance.ts (`TRACES`).
func Traces() []Trace {
	helloEvt := pageEvt(map[string]any{"kind": "hello", "appearance": "system"})
	commitEvt := HostEvent{Kind: "commit"}
	changedEvt := HostEvent{Kind: "values-changed"}
	return []Trace{
		{
			Name:  "a page's hello is answered with the host's, and its ready uncovers",
			Hosts: "any",
			Steps: []TraceStep{hostStep(helloEvt, true, helloSend(1)), hostStep(readyEvt(1), false)},
		},
		{
			Name:  "a ready older than the latest hello counts for nothing",
			Hosts: "any",
			Steps: []TraceStep{
				hostStep(helloEvt, true, helloSend(1)),
				hostStep(helloEvt, true, helloSend(2)),
				hostStep(readyEvt(1), true),
				hostStep(readyEvt(2), false),
			},
		},
		{
			Name:  "a ready for newer values counts",
			Hosts: "any",
			Steps: []TraceStep{
				hostStep(helloEvt, true, helloSend(1)),
				hostStep(changedEvt, true, valuesSend(2)),
				hostStep(readyEvt(2), false),
			},
		},
		{
			Name:  "a change of the values is sent, numbered, and asks nothing",
			Hosts: "any",
			Steps: []TraceStep{
				hostStep(helloEvt, true, helloSend(1)),
				hostStep(readyEvt(1), false),
				hostStep(changedEvt, false, valuesSend(2)),
			},
		},
		{
			Name:  "a hello covers a shown page again until its ready",
			Hosts: "any",
			Steps: []TraceStep{
				hostStep(helloEvt, true, helloSend(1)),
				hostStep(readyEvt(1), false),
				hostStep(helloEvt, true, helloSend(2)),
				hostStep(readyEvt(2), false),
			},
		},
		{
			Name:  "a bye covers until a ready answers a later hello",
			Hosts: "any",
			Steps: []TraceStep{
				hostStep(helloEvt, true, helloSend(1)),
				hostStep(readyEvt(1), false),
				hostStep(pageEvt(map[string]any{"kind": "bye"}), true),
				hostStep(readyEvt(1), true),
				hostStep(helloEvt, true, helloSend(2)),
				hostStep(readyEvt(2), false),
			},
		},
		{
			Name:  "a bye while a hello waits drops the ask: the leaving document's ready counts for nothing",
			Hosts: "any",
			Steps: []TraceStep{
				hostStep(helloEvt, true, helloSend(1)),
				hostStep(pageEvt(map[string]any{"kind": "bye"}), true),
				hostStep(readyEvt(1), true),
				hostStep(helloEvt, true, helloSend(2)),
				hostStep(readyEvt(2), false),
			},
		},
		{
			Name:  "a hello in another version stays covered and asks nothing",
			Hosts: "any",
			Steps: []TraceStep{
				hostStep(HostEvent{Kind: "page", Message: map[string]any{"kind": "hello", "version": 2}}, true),
				hostStep(readyEvt(1), true),
			},
		},
		{
			Name:  "unknown kinds and malformed messages change nothing",
			Hosts: "any",
			Steps: []TraceStep{
				hostStep(helloEvt, true, helloSend(1)),
				hostStep(pageEvt(map[string]any{"kind": "controls", "sequence": 1, "controls": []any{}}), true),
				hostStep(pageEvt(map[string]any{"kind": "ready", "sequence": -1}), true),
				hostStep(pageEvt(map[string]any{"kind": "ready", "version": 2, "sequence": 1}), true),
				hostStep(readyEvt(1), false),
			},
		},
		{
			Name:  "a commit covers and asks the new document; the document before's late ready counts for nothing",
			Hosts: "app",
			Steps: []TraceStep{
				hostStep(helloEvt, true, helloSend(1)),
				hostStep(readyEvt(1), false),
				hostStep(commitEvt, true, helloSend(2)),
				hostStep(readyEvt(1), true),
				hostStep(readyEvt(2), false),
			},
		},
		{
			Name:  "a new document's hello before its commit: the commit asks once more",
			Hosts: "app",
			Steps: []TraceStep{
				hostStep(helloEvt, true, helloSend(1)),
				hostStep(readyEvt(1), false),
				hostStep(helloEvt, true, helloSend(2)),
				hostStep(readyEvt(2), false),
				hostStep(commitEvt, true, helloSend(3)),
				hostStep(readyEvt(3), false),
			},
		},
		{
			Name:  "a commit before the page's hello: both are asked, the latest ready uncovers",
			Hosts: "app",
			Steps: []TraceStep{
				hostStep(commitEvt, true, helloSend(1)),
				hostStep(helloEvt, true, helloSend(2)),
				hostStep(readyEvt(1), true),
				hostStep(readyEvt(2), false),
			},
		},
		{
			Name:  "a page with no sign-in: its signedOut counts, and its ready keeps the cover",
			Hosts: "any",
			Steps: []TraceStep{
				hostStep(helloEvt, true, helloSend(1)),
				outStep(signedOutEvt(1)),
				outStep(readyEvt(1)),
			},
		},
		{
			Name:  "a signedOut older than the latest hello counts for nothing, before or after that hello's ready",
			Hosts: "any",
			Steps: []TraceStep{
				hostStep(helloEvt, true, helloSend(1)),
				hostStep(helloEvt, true, helloSend(2)),
				hostStep(signedOutEvt(1), true),
				hostStep(readyEvt(2), false),
				hostStep(signedOutEvt(1), false),
				outStep(signedOutEvt(2)),
			},
		},
		{
			Name:  "a signedOut after its hello's ready still counts: the page is covered again",
			Hosts: "any",
			Steps: []TraceStep{
				hostStep(helloEvt, true, helloSend(1)),
				hostStep(readyEvt(1), false),
				outStep(signedOutEvt(1)),
			},
		},
		{
			Name:  "a signedOut counts by its hello's number, whatever values came since",
			Hosts: "any",
			Steps: []TraceStep{
				hostStep(helloEvt, true, helloSend(1)),
				hostStep(changedEvt, true, valuesSend(2)),
				hostStep(readyEvt(2), false),
				outStep(signedOutEvt(1)),
			},
		},
		{
			Name:  "a signedOut numbered above the latest hello counts",
			Hosts: "any",
			Steps: []TraceStep{
				hostStep(helloEvt, true, helloSend(1)),
				outStep(signedOutEvt(2)),
			},
		},
		{
			Name:  "a bye drops the ask: the leaving document's late signedOut counts for nothing",
			Hosts: "any",
			Steps: []TraceStep{
				hostStep(helloEvt, true, helloSend(1)),
				hostStep(pageEvt(map[string]any{"kind": "bye"}), true),
				hostStep(signedOutEvt(1), true),
				hostStep(helloEvt, true, helloSend(2)),
				hostStep(readyEvt(2), false),
			},
		},
		{
			Name:  "a page in another version drops the ask: a late signedOut of the page before counts for nothing",
			Hosts: "any",
			Steps: []TraceStep{
				hostStep(helloEvt, true, helloSend(1)),
				hostStep(HostEvent{Kind: "page", Message: map[string]any{"kind": "hello", "version": 2}}, true),
				hostStep(signedOutEvt(1), true),
			},
		},
		{
			Name:  "a commit's hello numbers the new document: its signedOut counts, and the page's next hello is not answered",
			Hosts: "app",
			Steps: []TraceStep{
				hostStep(signedOutEvt(1), true),
				hostStep(commitEvt, true, helloSend(1)),
				outStep(signedOutEvt(1)),
				outStep(helloEvt),
			},
		},
		{
			Name:  "a commit asks the new document; the document before's late signedOut counts for nothing",
			Hosts: "app",
			Steps: []TraceStep{
				hostStep(helloEvt, true, helloSend(1)),
				hostStep(commitEvt, true, helloSend(2)),
				hostStep(signedOutEvt(1), true),
				hostStep(readyEvt(1), true),
				hostStep(readyEvt(2), false),
			},
		},
	}
}

func wAt(event WindowEvent, view WindowView, effects ...WindowEffect) WindowTraceStep {
	if effects == nil {
		effects = []WindowEffect{}
	}
	return WindowTraceStep{Event: event, View: view, Effects: effects}
}

func wState(name WindowStateName, recovered ...bool) WindowView {
	rec := false
	if len(recovered) > 0 {
		rec = recovered[0]
	}
	return WindowView{State: name, Recovered: rec}
}

func wConcat(groups ...[]WindowTraceStep) []WindowTraceStep {
	var out []WindowTraceStep
	for _, g := range groups {
		out = append(out, g...)
	}
	return out
}

// WindowTraces returns all 47 desktop app window conformance traces.
// Upstream: apps/p4/plugins/host-bridge/spec/conformance.ts (`WINDOW_TRACES`).
func WindowTraces() []WindowTrace {
	ask := WindowEffect{Kind: "ask"}
	wait := WindowEffect{Kind: "wait"}
	giveAgain := WindowEffect{Kind: "giveAgain"}
	sayHello := WindowEffect{Kind: "hello"}
	load := func(route string) WindowEffect { return WindowEffect{Kind: "load", Route: route} }
	committed := WindowEvent{Kind: "committed", Document: true, Settled: true}

	signIn := func(route string, recovered ...bool) []WindowTraceStep {
		rec := false
		if len(recovered) > 0 {
			rec = recovered[0]
		}
		return []WindowTraceStep{
			wAt(WindowEvent{Kind: "connected"}, wState(WindowOpening, rec), WindowEffect{Kind: "open"}),
			wAt(committed, wState(WindowOpening, rec)),
			wAt(WindowEvent{Kind: "navigationEnded", Settled: true}, wState(WindowChecking, rec), WindowEffect{Kind: "check"}),
			wAt(WindowEvent{Kind: "checked", Result: "valid", Measured: true}, wState(WindowLoading, rec), load(route)),
		}
	}
	show := func(recovered ...bool) []WindowTraceStep {
		rec := false
		if len(recovered) > 0 {
			rec = recovered[0]
		}
		return []WindowTraceStep{
			wAt(committed, wState(WindowLoading, rec), sayHello),
			wAt(WindowEvent{Kind: "ready"}, wState(WindowShown)),
		}
	}

	return []WindowTrace{
		{
			Name:  "after the sign-in, a restored window loads its route",
			Apps:  "both",
			Route: "/w/pi/notes?view=list",
			Steps: wConcat(signIn("/w/pi/notes?view=list"), show()),
		},
		{
			Name:  "a window with no route loads the root",
			Apps:  "both",
			Steps: wConcat(signIn("/"), show()),
		},
		{
			Name:  "a route under /_pi-roam/ is never loaded after a sign-in: the root instead",
			Apps:  "both",
			Route: "/_pi-roam/sign-in/owner/x",
			Steps: wConcat(signIn("/"), show()),
		},
		{
			Name:  "a route under /_p4/ is never loaded after a sign-in: the root instead",
			Apps:  "both",
			Route: "/_p4/sign-in/owner/x",
			Steps: wConcat(signIn("/"), show()),
		},
		{
			Name:  "a window not yet measured loads its route once measured",
			Apps:  "both",
			Route: "/w/pi",
			Steps: wConcat(
				signIn("/w/pi")[:3],
				[]WindowTraceStep{
					wAt(WindowEvent{Kind: "checked", Result: "valid", Measured: false}, wState(WindowMeasuring)),
					wAt(WindowEvent{Kind: "measured"}, wState(WindowLoading), load("/w/pi")),
				},
				show(),
			),
		},
		{
			Name: "a page crash reloads in place, never a sign-in; a page shown gives the recovery back",
			Apps: "both",
			Steps: wConcat(
				signIn("/"),
				show(),
				[]WindowTraceStep{
					wAt(WindowEvent{Kind: "crashed"}, wState(WindowLoading, true), giveAgain, WindowEffect{Kind: "reload"}),
				},
				show(true),
				[]WindowTraceStep{
					wAt(WindowEvent{Kind: "crashed"}, wState(WindowLoading, true), giveAgain, WindowEffect{Kind: "reload"}),
				},
			),
		},
		{
			Name: "a second crash before a page is shown: the fallback; Reload signs in with the kept sign-in and loads the route",
			Apps: "both",
			Steps: wConcat(
				signIn("/"),
				show(),
				[]WindowTraceStep{
					wAt(WindowEvent{Kind: "crashed"}, wState(WindowLoading, true), giveAgain, WindowEffect{Kind: "reload"}),
					wAt(WindowEvent{Kind: "crashed"}, WindowView{State: WindowFallback, Recovered: true, Reason: FallbackCrashed}, giveAgain),
					wAt(WindowEvent{Kind: "slow"}, WindowView{State: WindowFallback, Recovered: true, Reason: FallbackCrashed}),
					wAt(WindowEvent{Kind: "signInStarted", Route: "/w/pi/s/1?tab=2"}, wState(WindowConnecting), giveAgain, ask),
				},
				signIn("/w/pi/s/1?tab=2"),
				show(),
			),
		},
		{
			Name: "the Pi lost: waiting for its socket spends nothing, then the kept sign-in and the route",
			Apps: "both",
			Steps: wConcat(
				signIn("/"),
				show(),
				[]WindowTraceStep{
					wAt(WindowEvent{Kind: "lost", Route: "/w/pi/s/1"}, wState(WindowWaitingForPi, true), giveAgain, wait),
					wAt(WindowEvent{Kind: "waited"}, wState(WindowConnecting, true), ask),
					wAt(WindowEvent{Kind: "noPi"}, wState(WindowWaitingForPi, true), wait),
					wAt(WindowEvent{Kind: "waited"}, wState(WindowConnecting, true), ask),
					wAt(WindowEvent{Kind: "noPi"}, wState(WindowWaitingForPi, true), wait),
					wAt(WindowEvent{Kind: "waited"}, wState(WindowConnecting, true), ask),
				},
				signIn("/w/pi/s/1", true),
				show(true),
			),
		},
		{
			Name: "the Pi still unreachable after the wait: the fallback, with no Show anyway",
			Apps: "both",
			Steps: wConcat(
				signIn("/"),
				show(),
				[]WindowTraceStep{
					wAt(WindowEvent{Kind: "lost", Route: "/w/pi"}, wState(WindowWaitingForPi, true), giveAgain, wait),
					wAt(WindowEvent{Kind: "waited"}, wState(WindowConnecting, true), ask),
					wAt(WindowEvent{Kind: "connected"}, wState(WindowOpening, true), WindowEffect{Kind: "open"}),
					wAt(WindowEvent{Kind: "navigationEnded", Settled: true}, WindowView{State: WindowFallback, Recovered: true, Reason: FallbackUnreachable}),
					wAt(WindowEvent{Kind: "showAnyway"}, WindowView{State: WindowFallback, Recovered: true, Reason: FallbackUnreachable}),
				},
			),
		},
		{
			Name: "the kept sign-in refused: a fresh owner link, once more if refused; refused again, the fallback",
			Apps: "both",
			Steps: wConcat(
				signIn("/")[:3],
				[]WindowTraceStep{
					wAt(WindowEvent{Kind: "checked", Result: "refused", Measured: true}, wState(WindowRedeeming), WindowEffect{Kind: "redeem"}),
					wAt(WindowEvent{Kind: "redeemed", Result: "refused", Measured: true}, wState(WindowRedeeming), WindowEffect{Kind: "redeem"}),
					wAt(WindowEvent{Kind: "redeemed", Result: "refused", Measured: true}, WindowView{State: WindowFallback, Recovered: false, Reason: FallbackSignInRefused}),
					wAt(WindowEvent{Kind: "signInStarted"}, wState(WindowConnecting), giveAgain, ask),
				},
			),
		},
		{
			Name:  "no sign-in kept: an owner link redeemed, then the route",
			Apps:  "both",
			Route: "/w/pi",
			Steps: wConcat(
				signIn("/w/pi")[:3],
				[]WindowTraceStep{
					wAt(WindowEvent{Kind: "checked", Result: "none", Measured: true}, wState(WindowRedeeming), WindowEffect{Kind: "redeem"}),
					wAt(WindowEvent{Kind: "redeemed", Result: "kept", Measured: true}, wState(WindowLoading), load("/w/pi")),
				},
				show(),
			),
		},
		{
			Name: "a failed script on a covered page: one fresh hello; its failure too, the fallback; Show anyway shows the page",
			Apps: "both",
			Steps: wConcat(
				signIn("/"),
				[]WindowTraceStep{
					wAt(committed, wState(WindowLoading), sayHello),
					wAt(WindowEvent{Kind: "scriptFailed"}, wState(WindowLoading), sayHello),
					wAt(WindowEvent{Kind: "scriptFailed"}, WindowView{State: WindowFallback, Recovered: false, Reason: FallbackNotReady}),
					wAt(WindowEvent{Kind: "showAnyway"}, wState(WindowShown)),
					wAt(WindowEvent{Kind: "scriptFailed"}, wState(WindowShown), sayHello),
				},
			),
		},
		{
			Name: "Show anyway from the fallback keeps the page's navigation and its owed hello",
			Apps: "both",
			Steps: wConcat(
				signIn("/"),
				show(),
				[]WindowTraceStep{
					wAt(WindowEvent{Kind: "crashed"}, wState(WindowLoading, true), giveAgain, WindowEffect{Kind: "reload"}),
					wAt(committed, wState(WindowLoading, true), sayHello),
					wAt(WindowEvent{Kind: "navigationStarted"}, wState(WindowLoading, true)),
					wAt(WindowEvent{Kind: "scriptFailed"}, wState(WindowLoading, true)),
					wAt(WindowEvent{Kind: "lost"}, WindowView{State: WindowFallback, Recovered: true, Reason: FallbackUnreachable}, giveAgain),
					wAt(WindowEvent{Kind: "showAnyway"}, wState(WindowShown)),
					wAt(WindowEvent{Kind: "navigationEnded", Settled: true}, wState(WindowShown), sayHello),
				},
			),
		},
		{
			Name: "a commit under the fallback settles the navigation and clears the retry, as any commit",
			Apps: "both",
			Steps: wConcat(
				signIn("/"),
				show(),
				[]WindowTraceStep{
					wAt(WindowEvent{Kind: "crashed"}, wState(WindowLoading, true), giveAgain, WindowEffect{Kind: "reload"}),
					wAt(committed, wState(WindowLoading, true), sayHello),
					wAt(WindowEvent{Kind: "navigationStarted"}, wState(WindowLoading, true)),
					wAt(WindowEvent{Kind: "scriptFailed"}, wState(WindowLoading, true)),
					wAt(WindowEvent{Kind: "lost"}, WindowView{State: WindowFallback, Recovered: true, Reason: FallbackUnreachable}, giveAgain),
					wAt(committed, WindowView{State: WindowFallback, Recovered: true, Reason: FallbackUnreachable}),
					wAt(WindowEvent{Kind: "showAnyway"}, wState(WindowShown)),
					wAt(WindowEvent{Kind: "navigationEnded", Settled: true}, wState(WindowShown)),
				},
			),
		},
		{
			Name: "a navigation that ends under the fallback is over when Show anyway shows the page",
			Apps: "both",
			Steps: wConcat(
				signIn("/"),
				show(),
				[]WindowTraceStep{
					wAt(WindowEvent{Kind: "crashed"}, wState(WindowLoading, true), giveAgain, WindowEffect{Kind: "reload"}),
					wAt(committed, wState(WindowLoading, true), sayHello),
					wAt(WindowEvent{Kind: "navigationStarted"}, wState(WindowLoading, true)),
					wAt(WindowEvent{Kind: "lost"}, WindowView{State: WindowFallback, Recovered: true, Reason: FallbackUnreachable}, giveAgain),
					wAt(WindowEvent{Kind: "navigationEnded", Settled: true}, WindowView{State: WindowFallback, Recovered: true, Reason: FallbackUnreachable}),
					wAt(WindowEvent{Kind: "showAnyway"}, wState(WindowShown)),
					wAt(WindowEvent{Kind: "scriptFailed"}, wState(WindowShown), sayHello),
				},
			),
		},
		{
			Name: "a navigation that starts under the fallback is under way when Show anyway shows the page",
			Apps: "both",
			Steps: wConcat(
				signIn("/"),
				show(),
				[]WindowTraceStep{
					wAt(WindowEvent{Kind: "crashed"}, wState(WindowLoading, true), giveAgain, WindowEffect{Kind: "reload"}),
					wAt(committed, wState(WindowLoading, true), sayHello),
					wAt(WindowEvent{Kind: "lost"}, WindowView{State: WindowFallback, Recovered: true, Reason: FallbackUnreachable}, giveAgain),
					wAt(WindowEvent{Kind: "navigationStarted"}, WindowView{State: WindowFallback, Recovered: true, Reason: FallbackUnreachable}),
					wAt(WindowEvent{Kind: "showAnyway"}, wState(WindowShown)),
					wAt(WindowEvent{Kind: "scriptFailed"}, wState(WindowShown)),
					wAt(WindowEvent{Kind: "navigationEnded", Settled: true}, wState(WindowShown), sayHello),
				},
			),
		},
		{
			Name: "a hello asked under the fallback and delivered leaves nothing asked: Show anyway's page gets its fresh hello",
			Apps: "both",
			Steps: wConcat(
				signIn("/"),
				show(),
				[]WindowTraceStep{
					wAt(WindowEvent{Kind: "crashed"}, wState(WindowLoading, true), giveAgain, WindowEffect{Kind: "reload"}),
					wAt(committed, wState(WindowLoading, true), sayHello),
					wAt(WindowEvent{Kind: "navigationStarted"}, wState(WindowLoading, true)),
					wAt(WindowEvent{Kind: "scriptFailed"}, wState(WindowLoading, true)),
					wAt(WindowEvent{Kind: "lost"}, WindowView{State: WindowFallback, Recovered: true, Reason: FallbackUnreachable}, giveAgain),
					wAt(WindowEvent{Kind: "navigationEnded", Settled: true}, WindowView{State: WindowFallback, Recovered: true, Reason: FallbackUnreachable}, sayHello),
					wAt(WindowEvent{Kind: "delivered"}, WindowView{State: WindowFallback, Recovered: true, Reason: FallbackUnreachable}),
					wAt(WindowEvent{Kind: "showAnyway"}, wState(WindowShown)),
					wAt(WindowEvent{Kind: "scriptFailed"}, wState(WindowShown), sayHello),
				},
			),
		},
		{
			Name: "a hello asked under the fallback that fails clears the retry: Show anyway's page gets its fresh hello",
			Apps: "both",
			Steps: wConcat(
				signIn("/"),
				show(),
				[]WindowTraceStep{
					wAt(WindowEvent{Kind: "crashed"}, wState(WindowLoading, true), giveAgain, WindowEffect{Kind: "reload"}),
					wAt(committed, wState(WindowLoading, true), sayHello),
					wAt(WindowEvent{Kind: "navigationStarted"}, wState(WindowLoading, true)),
					wAt(WindowEvent{Kind: "scriptFailed"}, wState(WindowLoading, true)),
					wAt(WindowEvent{Kind: "lost"}, WindowView{State: WindowFallback, Recovered: true, Reason: FallbackUnreachable}, giveAgain),
					wAt(WindowEvent{Kind: "navigationEnded", Settled: true}, WindowView{State: WindowFallback, Recovered: true, Reason: FallbackUnreachable}, sayHello),
					wAt(WindowEvent{Kind: "scriptFailed"}, WindowView{State: WindowFallback, Recovered: true, Reason: FallbackUnreachable}),
					wAt(WindowEvent{Kind: "showAnyway"}, wState(WindowShown)),
					wAt(WindowEvent{Kind: "scriptFailed"}, wState(WindowShown), sayHello),
				},
			),
		},
		{
			Name: "an unsettled end under the fallback leaves a navigation under way, as on a page",
			Apps: "both",
			Steps: wConcat(
				signIn("/"),
				show(),
				[]WindowTraceStep{
					wAt(WindowEvent{Kind: "crashed"}, wState(WindowLoading, true), giveAgain, WindowEffect{Kind: "reload"}),
					wAt(committed, wState(WindowLoading, true), sayHello),
					wAt(WindowEvent{Kind: "lost"}, WindowView{State: WindowFallback, Recovered: true, Reason: FallbackUnreachable}, giveAgain),
					wAt(WindowEvent{Kind: "navigationEnded", Settled: false}, WindowView{State: WindowFallback, Recovered: true, Reason: FallbackUnreachable}),
					wAt(WindowEvent{Kind: "showAnyway"}, wState(WindowShown)),
					wAt(WindowEvent{Kind: "scriptFailed"}, wState(WindowShown)),
				},
			),
		},
		{
			Name: "a crash under the fallback takes Show anyway away: the document is gone",
			Apps: "both",
			Steps: wConcat(
				signIn("/"),
				[]WindowTraceStep{
					wAt(committed, wState(WindowLoading), sayHello),
					wAt(WindowEvent{Kind: "scriptFailed"}, wState(WindowLoading), sayHello),
					wAt(WindowEvent{Kind: "scriptFailed"}, WindowView{State: WindowFallback, Recovered: false, Reason: FallbackNotReady}),
					wAt(WindowEvent{Kind: "crashed"}, WindowView{State: WindowFallback, Recovered: false, Reason: FallbackNotReady}),
					wAt(WindowEvent{Kind: "showAnyway"}, WindowView{State: WindowFallback, Recovered: false, Reason: FallbackNotReady}),
					wAt(WindowEvent{Kind: "signInStarted"}, wState(WindowConnecting), giveAgain, ask),
				},
			),
		},
		{
			Name: "a commit under the fallback sets what Show anyway would show: a blank document, then the Pi's page",
			Apps: "both",
			Steps: wConcat(
				signIn("/"),
				[]WindowTraceStep{
					wAt(committed, wState(WindowLoading), sayHello),
					wAt(WindowEvent{Kind: "scriptFailed"}, wState(WindowLoading), sayHello),
					wAt(WindowEvent{Kind: "scriptFailed"}, WindowView{State: WindowFallback, Recovered: false, Reason: FallbackNotReady}),
					wAt(WindowEvent{Kind: "committed", Document: false, Settled: true}, WindowView{State: WindowFallback, Recovered: false, Reason: FallbackNotReady}),
					wAt(WindowEvent{Kind: "showAnyway"}, WindowView{State: WindowFallback, Recovered: false, Reason: FallbackNotReady}),
					wAt(committed, WindowView{State: WindowFallback, Recovered: false, Reason: FallbackNotReady}),
					wAt(WindowEvent{Kind: "showAnyway"}, wState(WindowShown)),
				},
			),
		},
		{
			Name: "a failed script on a shown page: one fresh hello; delivered, a later failure asks again; failed, the page stays shown and asks no more",
			Apps: "both",
			Steps: wConcat(
				signIn("/"),
				show(),
				[]WindowTraceStep{
					wAt(WindowEvent{Kind: "scriptFailed"}, wState(WindowShown), sayHello),
					wAt(WindowEvent{Kind: "delivered"}, wState(WindowShown)),
					wAt(WindowEvent{Kind: "scriptFailed"}, wState(WindowShown), sayHello),
					wAt(WindowEvent{Kind: "scriptFailed"}, wState(WindowShown)),
					wAt(WindowEvent{Kind: "scriptFailed"}, wState(WindowShown)),
					wAt(WindowEvent{Kind: "scriptFailed"}, wState(WindowShown)),
					wAt(WindowEvent{Kind: "delivered"}, wState(WindowShown)),
					wAt(WindowEvent{Kind: "scriptFailed"}, wState(WindowShown), sayHello),
				},
			),
		},
		{
			Name: "a script aborted by a navigation: owed to its end; a commit's hello carries it, an end without one asks once",
			Apps: "both",
			Steps: wConcat(
				signIn("/"),
				show(),
				[]WindowTraceStep{
					wAt(WindowEvent{Kind: "navigationStarted"}, wState(WindowShown)),
					wAt(WindowEvent{Kind: "scriptFailed"}, wState(WindowShown)),
					wAt(WindowEvent{Kind: "navigationEnded", Settled: true}, wState(WindowShown), sayHello),
					wAt(WindowEvent{Kind: "delivered"}, wState(WindowShown)),
					wAt(WindowEvent{Kind: "navigationStarted"}, wState(WindowShown)),
					wAt(WindowEvent{Kind: "scriptFailed"}, wState(WindowShown)),
					wAt(committed, wState(WindowLoading), sayHello),
					wAt(WindowEvent{Kind: "navigationEnded", Settled: true}, wState(WindowLoading)),
				},
			),
		},
		{
			Name: "a navigation that ended unsettled may still commit: a failed script is owed, not asked again",
			Apps: "both",
			Steps: wConcat(
				signIn("/"),
				show(),
				[]WindowTraceStep{
					wAt(WindowEvent{Kind: "navigationEnded", Settled: false}, wState(WindowShown)),
					wAt(WindowEvent{Kind: "scriptFailed"}, wState(WindowShown)),
					wAt(WindowEvent{Kind: "navigationEnded", Settled: true}, wState(WindowShown), sayHello),
				},
			),
		},
		{
			Name: "a page that never says ready: after a while Reload and Show anyway, never an action of the app's",
			Apps: "both",
			Steps: wConcat(
				signIn("/"),
				[]WindowTraceStep{
					wAt(committed, wState(WindowLoading), sayHello),
					wAt(WindowEvent{Kind: "slow"}, WindowView{State: WindowLoading, Recovered: false, Slow: true}),
					wAt(WindowEvent{Kind: "ready"}, wState(WindowShown)),
					wAt(committed, wState(WindowLoading), sayHello),
					wAt(WindowEvent{Kind: "slow"}, WindowView{State: WindowLoading, Recovered: false, Slow: true}),
					wAt(WindowEvent{Kind: "showAnyway"}, wState(WindowShown)),
				},
			),
		},
		{
			Name: "a page with no sign-in says signedOut before its ready: the signed-out cover stays",
			Apps: "both",
			Steps: wConcat(
				signIn("/"),
				[]WindowTraceStep{
					wAt(committed, wState(WindowLoading), sayHello),
					wAt(WindowEvent{Kind: "signedOut"}, wState(WindowSignedOut)),
					wAt(WindowEvent{Kind: "ready"}, wState(WindowSignedOut)),
					wAt(WindowEvent{Kind: "signInStarted"}, wState(WindowConnecting), giveAgain, ask),
				},
			),
		},
		{
			Name: "a signedOut heard during a navigation away waits for its end: an end without a commit applies it",
			Apps: "both",
			Steps: wConcat(
				signIn("/"),
				show(),
				[]WindowTraceStep{
					wAt(WindowEvent{Kind: "navigationStarted"}, wState(WindowShown)),
					wAt(WindowEvent{Kind: "signedOut"}, wState(WindowShown)),
					wAt(WindowEvent{Kind: "navigationEnded", Settled: true}, wState(WindowSignedOut)),
				},
			),
		},
		{
			Name: "a signedOut heard during a navigation away waits for its end: a commit drops it, the next page speaks for itself",
			Apps: "both",
			Steps: wConcat(
				signIn("/"),
				show(),
				[]WindowTraceStep{
					wAt(WindowEvent{Kind: "navigationStarted"}, wState(WindowShown)),
					wAt(WindowEvent{Kind: "signedOut"}, wState(WindowShown)),
					wAt(committed, wState(WindowLoading), sayHello),
					wAt(WindowEvent{Kind: "navigationEnded", Settled: true}, wState(WindowLoading)),
					wAt(WindowEvent{Kind: "ready"}, wState(WindowShown)),
				},
			),
		},
		{
			Name: "a kept signedOut goes with Show anyway; the end without a commit then applies it",
			Apps: "both",
			Steps: wConcat(
				signIn("/"),
				show(),
				[]WindowTraceStep{
					wAt(WindowEvent{Kind: "crashed"}, wState(WindowLoading, true), giveAgain, WindowEffect{Kind: "reload"}),
					wAt(committed, wState(WindowLoading, true), sayHello),
					wAt(WindowEvent{Kind: "navigationStarted"}, wState(WindowLoading, true)),
					wAt(WindowEvent{Kind: "signedOut"}, wState(WindowLoading, true)),
					wAt(WindowEvent{Kind: "lost"}, WindowView{State: WindowFallback, Recovered: true, Reason: FallbackUnreachable}, giveAgain),
					wAt(WindowEvent{Kind: "showAnyway"}, wState(WindowShown)),
					wAt(WindowEvent{Kind: "navigationEnded", Settled: true}, wState(WindowSignedOut)),
				},
			),
		},
		{
			Name: "under the fallback a commit drops a kept signedOut: the next end leaves the page to Show anyway",
			Apps: "both",
			Steps: wConcat(
				signIn("/"),
				show(),
				[]WindowTraceStep{
					wAt(WindowEvent{Kind: "crashed"}, wState(WindowLoading, true), giveAgain, WindowEffect{Kind: "reload"}),
					wAt(committed, wState(WindowLoading, true), sayHello),
					wAt(WindowEvent{Kind: "navigationStarted"}, wState(WindowLoading, true)),
					wAt(WindowEvent{Kind: "signedOut"}, wState(WindowLoading, true)),
					wAt(WindowEvent{Kind: "lost"}, WindowView{State: WindowFallback, Recovered: true, Reason: FallbackUnreachable}, giveAgain),
					wAt(committed, WindowView{State: WindowFallback, Recovered: true, Reason: FallbackUnreachable}),
					wAt(WindowEvent{Kind: "navigationEnded", Settled: true}, WindowView{State: WindowFallback, Recovered: true, Reason: FallbackUnreachable}),
					wAt(WindowEvent{Kind: "showAnyway"}, wState(WindowShown)),
				},
			),
		},
		{
			Name: "under the fallback an end without a commit applies a kept signedOut: Sign in, not Show anyway",
			Apps: "both",
			Steps: wConcat(
				signIn("/"),
				show(),
				[]WindowTraceStep{
					wAt(WindowEvent{Kind: "crashed"}, wState(WindowLoading, true), giveAgain, WindowEffect{Kind: "reload"}),
					wAt(committed, wState(WindowLoading, true), sayHello),
					wAt(WindowEvent{Kind: "navigationStarted"}, wState(WindowLoading, true)),
					wAt(WindowEvent{Kind: "signedOut"}, wState(WindowLoading, true)),
					wAt(WindowEvent{Kind: "lost"}, WindowView{State: WindowFallback, Recovered: true, Reason: FallbackUnreachable}, giveAgain),
					wAt(WindowEvent{Kind: "navigationEnded", Settled: true}, wState(WindowSignedOut, true)),
				},
			),
		},
		{
			Name: "a crash drops a kept signedOut: a failed reload is the Pi lost, not signed out",
			Apps: "both",
			Steps: wConcat(
				signIn("/"),
				show(),
				[]WindowTraceStep{
					wAt(WindowEvent{Kind: "navigationStarted"}, wState(WindowShown)),
					wAt(WindowEvent{Kind: "signedOut"}, wState(WindowShown)),
					wAt(WindowEvent{Kind: "crashed"}, wState(WindowLoading, true), giveAgain, WindowEffect{Kind: "reload"}),
					wAt(WindowEvent{Kind: "navigationEnded", Settled: true}, wState(WindowLoading, true)),
					wAt(WindowEvent{Kind: "lost"}, WindowView{State: WindowFallback, Recovered: true, Reason: FallbackUnreachable}, giveAgain),
				},
			),
		},
		{
			Name: "a sign-in drops a kept signedOut: its route's load ending without a commit leaves the window loading",
			Apps: "both",
			Steps: wConcat(
				signIn("/"),
				show(),
				[]WindowTraceStep{
					wAt(WindowEvent{Kind: "navigationStarted"}, wState(WindowShown)),
					wAt(WindowEvent{Kind: "signedOut"}, wState(WindowShown)),
					wAt(WindowEvent{Kind: "signInStarted"}, wState(WindowConnecting), giveAgain, ask),
				},
				signIn("/"),
				[]WindowTraceStep{
					wAt(WindowEvent{Kind: "navigationEnded", Settled: true}, wState(WindowLoading)),
				},
			),
		},
		{
			Name: "a crash under the fallback takes a kept signedOut with its document: the end keeps the fallback",
			Apps: "both",
			Steps: wConcat(
				signIn("/"),
				show(),
				[]WindowTraceStep{
					wAt(WindowEvent{Kind: "crashed"}, wState(WindowLoading, true), giveAgain, WindowEffect{Kind: "reload"}),
					wAt(committed, wState(WindowLoading, true), sayHello),
					wAt(WindowEvent{Kind: "navigationStarted"}, wState(WindowLoading, true)),
					wAt(WindowEvent{Kind: "signedOut"}, wState(WindowLoading, true)),
					wAt(WindowEvent{Kind: "lost"}, WindowView{State: WindowFallback, Recovered: true, Reason: FallbackUnreachable}, giveAgain),
					wAt(WindowEvent{Kind: "crashed"}, WindowView{State: WindowFallback, Recovered: true, Reason: FallbackUnreachable}),
					wAt(WindowEvent{Kind: "navigationEnded", Settled: true}, WindowView{State: WindowFallback, Recovered: true, Reason: FallbackUnreachable}),
					wAt(WindowEvent{Kind: "showAnyway"}, WindowView{State: WindowFallback, Recovered: true, Reason: FallbackUnreachable}),
				},
			),
		},
		{
			Name: "a crash into the fallback takes a kept signedOut with its document",
			Apps: "both",
			Steps: wConcat(
				signIn("/"),
				show(),
				[]WindowTraceStep{
					wAt(WindowEvent{Kind: "crashed"}, wState(WindowLoading, true), giveAgain, WindowEffect{Kind: "reload"}),
					wAt(committed, wState(WindowLoading, true), sayHello),
					wAt(WindowEvent{Kind: "navigationStarted"}, wState(WindowLoading, true)),
					wAt(WindowEvent{Kind: "signedOut"}, wState(WindowLoading, true)),
					wAt(WindowEvent{Kind: "crashed"}, WindowView{State: WindowFallback, Recovered: true, Reason: FallbackCrashed}, giveAgain),
					wAt(WindowEvent{Kind: "navigationEnded", Settled: true}, WindowView{State: WindowFallback, Recovered: true, Reason: FallbackCrashed}),
				},
			),
		},
		{
			Name: "a sign-in that fails into the fallback keeps no signedOut of the page before",
			Apps: "both",
			Steps: wConcat(
				signIn("/"),
				show(),
				[]WindowTraceStep{
					wAt(WindowEvent{Kind: "navigationStarted"}, wState(WindowShown)),
					wAt(WindowEvent{Kind: "signedOut"}, wState(WindowShown)),
					wAt(WindowEvent{Kind: "lost"}, wState(WindowWaitingForPi, true), giveAgain, wait),
					wAt(WindowEvent{Kind: "waited"}, wState(WindowConnecting, true), ask),
					wAt(WindowEvent{Kind: "connected"}, wState(WindowOpening, true), WindowEffect{Kind: "open"}),
					wAt(WindowEvent{Kind: "navigationEnded", Settled: true}, WindowView{State: WindowFallback, Recovered: true, Reason: FallbackUnreachable}),
					wAt(WindowEvent{Kind: "navigationEnded", Settled: true}, WindowView{State: WindowFallback, Recovered: true, Reason: FallbackUnreachable}),
				},
			),
		},
		{
			Name: "a late signedOut of a crashed document counts for nothing: the reload's page is shown",
			Apps: "both",
			Steps: wConcat(
				signIn("/"),
				show(),
				[]WindowTraceStep{
					wAt(WindowEvent{Kind: "crashed"}, wState(WindowLoading, true), giveAgain, WindowEffect{Kind: "reload"}),
					wAt(WindowEvent{Kind: "signedOut"}, wState(WindowLoading, true)),
				},
				show(true),
			),
		},
		{
			Name:  "the page says it has no sign-in: the signed-out cover; Sign in starts a sign-in with the kept route",
			Apps:  "both",
			Route: "/w/pi",
			Steps: wConcat(
				signIn("/w/pi"),
				show(),
				[]WindowTraceStep{
					wAt(WindowEvent{Kind: "signedOut"}, wState(WindowSignedOut)),
					wAt(WindowEvent{Kind: "crashed"}, wState(WindowSignedOut)),
					wAt(WindowEvent{Kind: "signInStarted"}, wState(WindowConnecting), giveAgain, ask),
				},
				signIn("/w/pi"),
			),
		},
		{
			Name: "WebView2's browser process gone while measuring: the load once measured makes the new web view, and owes no hello",
			Apps: "windows",
			Steps: wConcat(
				signIn("/")[:3],
				[]WindowTraceStep{
					wAt(WindowEvent{Kind: "checked", Result: "valid", Measured: false}, wState(WindowMeasuring)),
					wAt(committed, wState(WindowMeasuring)),
					wAt(WindowEvent{Kind: "browserGone"}, wState(WindowMeasuring)),
					wAt(WindowEvent{Kind: "browserGone"}, wState(WindowMeasuring)),
					wAt(WindowEvent{Kind: "measured"}, wState(WindowLoading), WindowEffect{Kind: "recreate"}, load("/")),
				},
				show(),
			),
		},
		{
			Name: "WebView2's browser process gone under the fallback: no Show anyway, and no new web view until the person's Reload",
			Apps: "windows",
			Steps: wConcat(
				signIn("/"),
				[]WindowTraceStep{
					wAt(committed, wState(WindowLoading), sayHello),
					wAt(WindowEvent{Kind: "scriptFailed"}, wState(WindowLoading), sayHello),
					wAt(WindowEvent{Kind: "scriptFailed"}, WindowView{State: WindowFallback, Recovered: false, Reason: FallbackNotReady}),
					wAt(WindowEvent{Kind: "browserGone"}, WindowView{State: WindowFallback, Recovered: false, Reason: FallbackNotReady}),
					wAt(WindowEvent{Kind: "showAnyway"}, WindowView{State: WindowFallback, Recovered: false, Reason: FallbackNotReady}),
					wAt(WindowEvent{Kind: "browserGone"}, WindowView{State: WindowFallback, Recovered: false, Reason: FallbackNotReady}),
					wAt(WindowEvent{Kind: "signInStarted"}, wState(WindowConnecting), giveAgain, WindowEffect{Kind: "recreate"}, ask),
				},
			),
		},
		{
			Name: "WebView2's browser process gone: a new web view loads the route; a page shown gives the recovery back",
			Apps: "windows",
			Steps: wConcat(
				signIn("/"),
				show(),
				[]WindowTraceStep{
					wAt(WindowEvent{Kind: "browserGone", Route: "/w/pi/s/1"}, wState(WindowLoading, true), giveAgain, WindowEffect{Kind: "recreate"}, load("/w/pi/s/1")),
				},
				show(true),
			),
		},
		{
			Name: "WebView2's browser process gone twice before a page is shown: the fallback; the person's Reload makes the new web view",
			Apps: "windows",
			Steps: wConcat(
				signIn("/"),
				show(),
				[]WindowTraceStep{
					wAt(WindowEvent{Kind: "browserGone", Route: "/w/pi"}, wState(WindowLoading, true), giveAgain, WindowEffect{Kind: "recreate"}, load("/w/pi")),
					wAt(WindowEvent{Kind: "browserGone"}, WindowView{State: WindowFallback, Recovered: true, Reason: FallbackCrashed}, giveAgain),
					wAt(WindowEvent{Kind: "signInStarted", Route: "/w/pi"}, wState(WindowConnecting), giveAgain, WindowEffect{Kind: "recreate"}, ask),
				},
				signIn("/w/pi"),
			),
		},
		{
			Name:  "a run started again during a sign-in starts it over, the restored route kept",
			Apps:  "mac",
			Route: "/w/pi",
			Steps: wConcat(
				[]WindowTraceStep{
					wAt(WindowEvent{Kind: "runStarted"}, wState(WindowConnecting), giveAgain, ask),
					wAt(WindowEvent{Kind: "noPi"}, wState(WindowWaitingForPi), wait),
					wAt(WindowEvent{Kind: "runStarted"}, wState(WindowConnecting), giveAgain, ask),
				},
				signIn("/w/pi")[:3],
				[]WindowTraceStep{
					wAt(WindowEvent{Kind: "runStarted"}, wState(WindowConnecting), giveAgain, ask),
				},
				signIn("/w/pi"),
				show(),
			),
		},
		{
			Name: "a run started again during a sign-in keeps the recovery: the next failure is the fallback",
			Apps: "mac",
			Steps: wConcat(
				signIn("/")[:3],
				[]WindowTraceStep{
					wAt(WindowEvent{Kind: "checked", Result: "failed", Measured: true}, wState(WindowWaitingForPi, true), wait),
					wAt(WindowEvent{Kind: "runStarted"}, wState(WindowConnecting, true), giveAgain, ask),
				},
				signIn("/", true)[:3],
				[]WindowTraceStep{
					wAt(WindowEvent{Kind: "checked", Result: "failed", Measured: true}, WindowView{State: WindowFallback, Recovered: true, Reason: FallbackUnreachable}),
					wAt(WindowEvent{Kind: "runStarted"}, WindowView{State: WindowFallback, Recovered: true, Reason: FallbackUnreachable}),
				},
			),
		},
		{
			Name: "a run started again in opening keeps no document of the sign-in before",
			Apps: "mac",
			Steps: []WindowTraceStep{
				wAt(WindowEvent{Kind: "connected"}, wState(WindowOpening), WindowEffect{Kind: "open"}),
				wAt(committed, wState(WindowOpening)),
				wAt(WindowEvent{Kind: "runStarted"}, wState(WindowConnecting), giveAgain, ask),
				wAt(WindowEvent{Kind: "connected"}, wState(WindowOpening), WindowEffect{Kind: "open"}),
				wAt(WindowEvent{Kind: "navigationEnded", Settled: true}, wState(WindowWaitingForPi, true), wait),
			},
		},
		{
			Name: "a run started again while redeeming starts over: a refused link is redeemed once more before the fallback",
			Apps: "mac",
			Steps: wConcat(
				signIn("/")[:3],
				[]WindowTraceStep{
					wAt(WindowEvent{Kind: "checked", Result: "refused", Measured: true}, wState(WindowRedeeming), WindowEffect{Kind: "redeem"}),
					wAt(WindowEvent{Kind: "redeemed", Result: "refused", Measured: true}, wState(WindowRedeeming), WindowEffect{Kind: "redeem"}),
					wAt(WindowEvent{Kind: "runStarted"}, wState(WindowConnecting), giveAgain, ask),
				},
				signIn("/")[:3],
				[]WindowTraceStep{
					wAt(WindowEvent{Kind: "checked", Result: "refused", Measured: true}, wState(WindowRedeeming), WindowEffect{Kind: "redeem"}),
					wAt(WindowEvent{Kind: "redeemed", Result: "refused", Measured: true}, wState(WindowRedeeming), WindowEffect{Kind: "redeem"}),
					wAt(WindowEvent{Kind: "redeemed", Result: "refused", Measured: true}, WindowView{State: WindowFallback, Recovered: false, Reason: FallbackSignInRefused}),
				},
			),
		},
		{
			Name:  "a run started again outside a sign-in leaves the window as it is, a hello owed included",
			Apps:  "mac",
			Route: "/w/pi",
			Steps: wConcat(
				signIn("/w/pi")[:3],
				[]WindowTraceStep{
					wAt(WindowEvent{Kind: "checked", Result: "valid", Measured: false}, wState(WindowMeasuring)),
					wAt(committed, wState(WindowMeasuring)),
					wAt(WindowEvent{Kind: "runStarted"}, wState(WindowMeasuring)),
					wAt(WindowEvent{Kind: "measured"}, wState(WindowLoading), load("/w/pi"), sayHello),
					wAt(committed, wState(WindowLoading), sayHello),
					wAt(WindowEvent{Kind: "runStarted"}, wState(WindowLoading)),
					wAt(WindowEvent{Kind: "ready"}, wState(WindowShown)),
					wAt(WindowEvent{Kind: "runStarted"}, wState(WindowShown)),
					wAt(WindowEvent{Kind: "signedOut"}, wState(WindowSignedOut)),
					wAt(WindowEvent{Kind: "runStarted"}, wState(WindowSignedOut)),
				},
			),
		},
	}
}

// BuildConformanceSpec returns the complete ERNDL-1474 conformance suite struct.
func BuildConformanceSpec() ConformanceSpec {
	return ConformanceSpec{
		Spec:         SpecID,
		Version:      Version,
		HostMessages: HostMessages(),
		PageMessages: PageMessages(),
		RouteKeys:    RouteKeys(),
		Traces:       Traces(),
		WindowTraces: WindowTraces(),
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits [20]byte
	i := len(digits)
	for n > 0 {
		i--
		digits[i] = byte('0' + n%10)
		n /= 10
	}
	return string(digits[i:])
}
