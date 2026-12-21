package control

import (
	"reflect"
	"slices"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
)

// Ports apps/p4/plugins/control/test/answer.test.ts.

func recordWith(override func(*base.ApplyRecord)) base.ApplyRecord {
	rec := base.ApplyRecord{
		Seq:           3,
		AppliedAt:     1_700_000_000_000,
		Steps:         []base.ApplyStepRecord{},
		Stopped:       nil,
		RestartNeeded: []string{},
		Comparison:    base.BaseComparison{Kind: "compared"},
	}
	if override != nil {
		override(&rec)
	}
	return rec
}

func TestApplyAnswer(t *testing.T) {
	t.Run("one_line_per_host_with_indented_failures", func(t *testing.T) {
		rec := recordWith(func(r *base.ApplyRecord) {
			r.Steps = []base.ApplyStepRecord{
				{
					Name:  "server",
					Hosts: []base.AppliedHost{{Kind: "reloaded", Host: "server", Failed: []base.FailedPlugin{}}},
				},
				{
					Name: "workers",
					Hosts: []base.AppliedHost{
						{
							Kind: "reloaded",
							Host: "s1",
							Failed: []base.FailedPlugin{
								{
									Plugin: "probe",
									Lines:  []string{`plugin "probe": its worker facet failed to build:`, `worker.ts:3:7: Expected ";"`},
								},
								{
									Plugin: "other",
									Lines:  []string{"other: broken"},
								},
							},
						},
						{Kind: "stopped", Host: "s2"},
						{Kind: "failed", Host: "s3", Lines: []string{"unavailable: runner: exited (code 1)"}},
					},
				},
			}
		})
		got := ApplyAnswerWithRestartBy(rec, "pig-roam restart")
		wantLines := []string{
			"server  server  reloaded",
			"workers  s1  failed: probe, other",
			`    plugin "probe": its worker facet failed to build:`,
			`    worker.ts:3:7: Expected ";"`,
			"    other: broken",
			"workers  s2  stopped",
			"workers  s3  failed",
			"    unavailable: runner: exited (code 1)",
		}
		if !reflect.DeepEqual(got.ApplyRecord, rec) {
			t.Fatalf("record mutated: got %+v, want %+v", got.ApplyRecord, rec)
		}
		if !slices.Equal(got.Lines, wantLines) {
			t.Fatalf("Lines =\n%#v\nwant\n%#v", got.Lines, wantLines)
		}
	})

	t.Run("names_stopped_step_with_lines", func(t *testing.T) {
		rec := recordWith(func(r *base.ApplyRecord) {
			r.Stopped = &base.ApplyStopped{Step: "web", Lines: []string{"aborted", "the page build waited"}}
		})
		got := ApplyAnswerWithRestartBy(rec, "pig-roam restart")
		if !reflect.DeepEqual(got.Stopped, rec.Stopped) {
			t.Fatalf("Stopped = %+v", got.Stopped)
		}
		want := []string{"stopped at its web step", "    aborted", "    the page build waited"}
		if !slices.Equal(got.Lines, want) {
			t.Fatalf("Lines = %#v, want %#v", got.Lines, want)
		}
	})

	t.Run("names_restart_needed_and_base_not_compared", func(t *testing.T) {
		rec := recordWith(func(r *base.ApplyRecord) {
			r.RestartNeeded = []string{"/p4/src/api/v1/index.ts", "/p4/src/api/v1/worker.ts"}
			r.Comparison = base.BaseComparison{
				Kind:   "not_compared",
				Failed: []base.BaseComparisonFailure{{Base: base.BaseServer, Error: "Error: a syntax error"}},
			}
		})
		got := ApplyAnswer(rec)
		want := []string{
			"restart needed: /p4/src/api/v1/index.ts, /p4/src/api/v1/worker.ts (pig-roam restart applies it)",
			"base not compared: server: Error: a syntax error",
		}
		if !slices.Equal(got.Lines, want) {
			t.Fatalf("Lines = %#v, want %#v", got.Lines, want)
		}

		toolRec := recordWith(func(r *base.ApplyRecord) {
			r.RestartNeeded = []string{"/p4/src/server.ts"}
		})
		toolAns := ApplyAnswerWithRestartBy(toolRec, RestartTool)
		wantLine := "restart needed: /p4/src/server.ts (" + RestartTool + " applies it)"
		if !slices.Contains(toolAns.Lines, wantLine) {
			t.Fatalf("Lines = %#v, want %q", toolAns.Lines, wantLine)
		}
	})
}
