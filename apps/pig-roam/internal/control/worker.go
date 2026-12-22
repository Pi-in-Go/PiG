package control

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/durable"
)

// RestartFrom is the memo key a restart call records before asking the server
// to restart: when the server it asked started (upstream worker.ts).
const RestartFrom = "pi.control.restart-from"

// RestartWait is how long a restart's call waits, once the server answered, for
// the server's close to end the session's worker (upstream RESTART_WAIT_MS).
const RestartWait = 120_000 * time.Millisecond

// ReplacedText is what the apply tool says when the control object answering
// it was replaced before returning (upstream worker.ts).
const ReplacedText = "The control object was replaced before this call returned. A rollout that already started continues; check the Plugins page for the latest record and pending changes."

// RestartedText is what the restart tool says when a rerun after restart
// observes a newer server start time.
const RestartedText = "The server restarted; your run goes on."

// Apply tool answer kinds.
const (
	ApplyToolKindApplied  = "applied"
	ApplyToolKindReplaced = "replaced"
)

// ApplyToolAnswer is the structured output of the agents' apply tool
// (upstream worker.ts `ApplyToolAnswer`).
type ApplyToolAnswer struct {
	Kind    string            `json:"kind"` // "applied" | "replaced"
	Plugins []string          `json:"plugins,omitempty"`
	Record  *base.ApplyRecord `json:"record,omitempty"`
}

// RestartToolAnswer is the structured output of the agents' restart tool.
type RestartToolAnswer struct {
	Restarted bool `json:"restarted"`
}

// AgentPluginsClient is the worker's view of `<plugin>.agent-plugins { session }`.
type AgentPluginsClient interface {
	Started() base.EpochMs
	Apply(ctx context.Context) (AgentApplied, error)
	Restart(ctx context.Context) error
}

// ChordCallScope runs fn with a live AgentPluginsClient scoped to the tool
// call (upstream `chord(ctx => ctx.get(AgentPlugins, { session }), context)`).
type ChordCallScope interface {
	WithAgentPlugins(ctx context.Context, session base.SessionId, fn func(ctx context.Context, ref AgentPluginsClient) error) error
}

// DirectAgentPluginsScope adapts an AgentPluginsObject directly as a
// ChordCallScope (useful for unit tests and in-process wiring).
func DirectAgentPluginsScope(obj *AgentPluginsObject) ChordCallScope {
	return directScope{obj: obj}
}

type directScope struct {
	obj *AgentPluginsObject
}

func (d directScope) WithAgentPlugins(ctx context.Context, session base.SessionId, fn func(ctx context.Context, ref AgentPluginsClient) error) error {
	return fn(ctx, directClient{obj: d.obj, session: session})
}

type directClient struct {
	obj     *AgentPluginsObject
	session base.SessionId
}

func (c directClient) Started() base.EpochMs { return c.obj.Started() }
func (c directClient) Apply(ctx context.Context) (AgentApplied, error) {
	return c.obj.Apply(ctx, c.session)
}
func (c directClient) Restart(ctx context.Context) error {
	return c.obj.Restart(ctx, c.session)
}

// WorkerOptions configures BuildExtension. Zero values use upstream defaults.
type WorkerOptions struct {
	// RestartWait overrides RestartWait when positive.
	RestartWait time.Duration
}

// BuildExtension builds the control plugin's worker extension (`<plugin>.agent`)
// in namespace ControlTools with the hidden apply and restart tools
// (upstream worker.ts).
func BuildExtension(session base.SessionId, scope ChordCallScope, opts ...WorkerOptions) harness.HarnessPluginExtension {
	waitDur := RestartWait
	if len(opts) > 0 && opts[0].RestartWait > 0 {
		waitDur = opts[0].RestartWait
	}
	tools := []harness.HarnessTool{
		applyHarnessTool(session, scope),
		restartHarnessTool(session, scope, waitDur),
	}
	regs := make([]*durable.ToolRegistration, len(tools))
	for i, t := range tools {
		regs[i] = harness.InstalledTool(t)
	}
	return harness.HarnessPluginExtension{
		Extension: &durable.Extension{
			Name: PluginID(ShortAgent),
			Namespace: &durable.ToolNamespace{
				Name: ControlTools,
				Description: "Apply your edits of PiG Roam's plugins (their files on the server's machine) and restart the server for " +
					"edits of its own code; both need Work on This device.",
			},
			Tools: regs,
		},
		Tools: tools,
	}
}

func applyHarnessTool(session base.SessionId, scope ChordCallScope) harness.HarnessTool {
	return harness.HarnessTool{
		Direct: false,
		ToolRegistration: &durable.ToolRegistration{
			ToolSchema: ai.ToolSchema{
				Name: ApplyTool,
				Description: "Builds the plugins whose files changed and loads them everywhere they run (the server, every session's " +
					`worker, this one too, and the open pages), as pig-roam apply does. Answers { kind: "applied", plugins, ` +
					"record }: the plugins it added, changed or removed, and the apply's record (each step's hosts, what failed " +
					"there with Chord's file:line:column: text lines, the step that stopped it, and restartNeeded: the files " +
					fmt.Sprintf("of PiG Roam's own code that changed, which only a restart loads: %s). An apply that reloads the ", RestartTool) +
					`control plugin's own server code may answer only { kind: "replaced" }: the object answering it was ` +
					"replaced; check the Plugins page for the latest record and pending changes. Needs Work on This device.",
				Parameters: map[string]any{
					"type":                 "object",
					"properties":           map[string]any{},
					"additionalProperties": false,
				},
			},
			StructuredOutputSchema: map[string]any{
				"anyOf": []any{
					map[string]any{
						"type": "object",
						"properties": map[string]any{
							"kind":    map[string]any{"const": ApplyToolKindApplied},
							"plugins": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
							"record":  map[string]any{"type": "object"},
						},
						"required": []any{"kind", "plugins", "record"},
					},
					map[string]any{
						"type": "object",
						"properties": map[string]any{
							"kind": map[string]any{"const": ApplyToolKindReplaced},
						},
						"required": []any{"kind"},
					},
				},
			},
			Execute: func(ctx context.Context, _ any, _ durable.ToolExecutionApi) (durable.ToolExecutionResult, error) {
				if scope == nil {
					return durable.ToolExecutionResult{}, fmt.Errorf("control: agent-plugins scope unavailable")
				}
				var applied *AgentApplied
				err := scope.WithAgentPlugins(ctx, session, func(ctx context.Context, ref AgentPluginsClient) error {
					res, err := ref.Apply(ctx)
					if err != nil {
						return err
					}
					applied = &res
					return nil
				})
				if err != nil {
					if _, released := data.IsChordErrorCode(err, data.CodeReleased); released {
						return durable.ToolExecutionResult{
							StructuredOutput:    ApplyToolAnswer{Kind: ApplyToolKindReplaced},
							HasStructuredOutput: true,
							Output:              []ai.ToolResultMessageContent{ai.TextContent{Text: ReplacedText}},
						}, nil
					}
					return durable.ToolExecutionResult{}, err
				}
				rec := applied.Record
				isErr := FailedApply(*applied)
				return durable.ToolExecutionResult{
					StructuredOutput: ApplyToolAnswer{
						Kind:    ApplyToolKindApplied,
						Plugins: applied.Plugins,
						Record:  &rec,
					},
					HasStructuredOutput: true,
					Output:              []ai.ToolResultMessageContent{ai.TextContent{Text: AppliedText(*applied)}},
					IsError:             &isErr,
				}, nil
			},
		},
	}
}

func restartHarnessTool(session base.SessionId, scope ChordCallScope, waitDur time.Duration) harness.HarnessTool {
	return harness.HarnessTool{
		Direct: false,
		Scope:  "main",
		ToolRegistration: &durable.ToolRegistration{
			ToolSchema: ai.ToolSchema{
				Name: RestartTool,
				Description: "Restarts the server, which loads the changed files of PiG Roam's own code (an apply's restartNeeded). The " +
					"server stops and starts again at once, this session's worker with it; your run continues after the " +
					"restart, and this call answers then ({ restarted: true }). Only where a supervisor runs the server " +
					"(pig-roam start): refused otherwise, with why. Needs Work on This device.",
				Parameters: map[string]any{
					"type":                 "object",
					"properties":           map[string]any{},
					"additionalProperties": false,
				},
			},
			Replay: durable.ReplaySafe,
			StructuredOutputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"restarted": map[string]any{"const": true},
				},
				"required": []any{"restarted"},
			},
			Execute: func(ctx context.Context, _ any, api durable.ToolExecutionApi) (durable.ToolExecutionResult, error) {
				if scope == nil {
					return durable.ToolExecutionResult{}, fmt.Errorf("control: agent-plugins scope unavailable")
				}
				var restarted bool
				err := scope.WithAgentPlugins(ctx, session, func(ctx context.Context, ref AgentPluginsClient) error {
					now := float64(ref.Started())
					memoVal, err := api.MemoCandidate(ctx, RestartFrom, now)
					if err != nil {
						return err
					}
					if !sameEpoch(memoVal, now) {
						restarted = true
						return nil
					}
					if err := ref.Restart(ctx); err != nil {
						return err
					}
					restarted = false
					return nil
				})
				if err != nil {
					return durable.ToolExecutionResult{}, err
				}
				if restarted {
					return durable.ToolExecutionResult{
						StructuredOutput:    RestartToolAnswer{Restarted: true},
						HasStructuredOutput: true,
						Output:              []ai.ToolResultMessageContent{ai.TextContent{Text: RestartedText}},
					}, nil
				}
				timer := time.NewTimer(waitDur)
				defer timer.Stop()
				select {
				case <-ctx.Done():
					return durable.ToolExecutionResult{}, ctx.Err()
				case <-timer.C:
					return durable.ToolExecutionResult{}, errors.New("control: the server took the restart but has not restarted within 2 minutes: ask a person to look at it")
				}
			},
		},
	}
}

func sameEpoch(memoVal any, now float64) bool {
	switch v := memoVal.(type) {
	case float64:
		return v == now
	case int64:
		return float64(v) == now
	case int:
		return float64(v) == now
	case base.EpochMs:
		return float64(v) == now
	default:
		return false
	}
}

// AppliedText formats an AgentApplied's text for the model and the card: what
// it applied, then the record's lines (upstream worker.ts `appliedText`).
func AppliedText(applied AgentApplied) string {
	var head string
	switch len(applied.Plugins) {
	case 0:
		head = "Applied: nothing changed"
	case 1:
		head = fmt.Sprintf("Applied: 1 plugin (%s)", applied.Plugins[0])
	default:
		head = fmt.Sprintf("Applied: %d plugins (%s)", len(applied.Plugins), strings.Join(applied.Plugins, ", "))
	}
	ans := ApplyAnswerWithRestartBy(applied.Record, RestartTool)
	lines := make([]string, 0, 1+len(ans.Lines))
	lines = append(lines, head)
	lines = append(lines, ans.Lines...)
	return strings.Join(lines, "\n")
}

// FailedApply reports whether an apply failed somewhere: a plugin failing on a
// host, a host failing, or the apply stopped (upstream worker.ts `failedApply`).
func FailedApply(applied AgentApplied) bool {
	if applied.Record.Stopped != nil {
		return true
	}
	for _, step := range applied.Record.Steps {
		for _, h := range step.Hosts {
			if h.Kind == "failed" {
				return true
			}
			if h.Kind == "reloaded" && len(h.Failed) > 0 {
				return true
			}
		}
	}
	return false
}
