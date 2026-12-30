package roamapi

import (
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins"
	"github.com/Pi-in-Go/PiG/chord/nextnode/workers"
)

// Worker control messages between the server and a session worker
// (apps/p4/src/api/v1/shared/control.ts).

// Re-exported types and helpers from Chord workers.
type (
	CrossedError  = workers.CrossedError
	CrossedReport = workers.CrossedReport
	Runs          = workers.Runs
	StartSet      = workers.StartSet
)

// Crossed converts an error into a serializable CrossedError.
func Crossed(err any) CrossedError { return workers.Crossed(err) }

// Uncrossed reconstructs an error from a CrossedError.
func Uncrossed(err CrossedError) error { return workers.Uncrossed(err) }

// CrossedReportOf converts a host.ReloadReport into a CrossedReport.
func CrossedReportOf(report host.ReloadReport) CrossedReport { return workers.CrossedReportOf(report) }

// UncrossedReport reconstructs a host.ReloadReport from a CrossedReport.
func UncrossedReport(report CrossedReport) host.ReloadReport { return workers.UncrossedReport(report) }

// RunsAll reports whether runs covers all scripts.
func RunsAll(runs Runs, scripts []plugins.PluginScript) bool { return workers.RunsAll(runs, scripts) }

// StartSetOf computes the StartSet for scripts.
func StartSetOf(scripts []plugins.PluginScript) StartSet { return workers.StartSetOf(scripts) }

// SameStart reports whether start matches scripts.
func SameStart(start StartSet, scripts []plugins.PluginScript) bool {
	return workers.SameStart(start, scripts)
}

// ToWorkerKind identifies a control message sent from the server to a worker.
type ToWorkerKind string

const (
	ToWorkerStart    ToWorkerKind = "start"
	ToWorkerReload   ToWorkerKind = "reload"
	ToWorkerShutdown ToWorkerKind = "shutdown"
)

// ToWorker is a control message sent by the server to a session worker.
type ToWorker struct {
	Kind    ToWorkerKind           `json:"kind"`
	Session SessionID              `json:"session,omitempty"`
	Dir     string                 `json:"dir,omitempty"`
	Lock    string                 `json:"lock,omitempty"`
	IdleMs  int64                  `json:"idleMs,omitempty"`
	Scripts []plugins.PluginScript `json:"scripts,omitempty"`
}

// FromWorkerKind identifies a control message sent from a worker to the server.
type FromWorkerKind string

const (
	FromWorkerLocked       FromWorkerKind = "locked"
	FromWorkerReady        FromWorkerKind = "ready"
	FromWorkerReloaded     FromWorkerKind = "reloaded"
	FromWorkerReloadFailed FromWorkerKind = "reload_failed"
	FromWorkerEnding       FromWorkerKind = "ending"
	FromWorkerClosed       FromWorkerKind = "closed"
)

// FromWorker is a control message sent by a session worker to the server.
type FromWorker struct {
	Kind   FromWorkerKind `json:"kind"`
	Report *CrossedReport `json:"report,omitempty"`
	Error  *CrossedError  `json:"error,omitempty"`
	Runs   Runs           `json:"runs,omitempty"`
}

// WorkerEnvelope wraps a control message on the shared IPC channel: { p4: message }.
type WorkerEnvelope struct {
	P4 any `json:"p4"`
}

// WorkerMessage wraps message in a WorkerEnvelope.
func WorkerMessage(message any) WorkerEnvelope {
	return WorkerEnvelope{P4: message}
}

// WorkerControl extracts a control message from an IPC message, or returns (nil, false)
// when message is not a control envelope (e.g. a link frame).
func WorkerControl(message any) (any, bool) {
	switch m := message.(type) {
	case WorkerEnvelope:
		return m.P4, true
	case *WorkerEnvelope:
		if m == nil {
			return nil, false
		}
		return m.P4, true
	case map[string]any:
		val, ok := m["p4"]
		return val, ok
	default:
		return nil, false
	}
}
