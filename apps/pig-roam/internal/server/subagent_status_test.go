package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/signin"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/subagents"
	"github.com/Pi-in-Go/PiG/durable"
	durableharness "github.com/Pi-in-Go/PiG/durable/harness"
)

type subagentsTasksResponse struct {
	Plugin               string                          `json:"plugin"`
	ToolName             string                          `json:"toolName"`
	MainSender           string                          `json:"mainSender"`
	ToolsKindName        string                          `json:"toolsKindName"`
	MessageCount         int                             `json:"messageCount"`
	SessionAvailable     bool                            `json:"sessionAvailable"`
	Scheduling           string                          `json:"scheduling"`
	HostTopLevel         *bool                           `json:"hostTopLevel,omitempty"`
	SelectedCaller       *runtime.DurableTaskCallerView  `json:"selectedCaller,omitempty"`
	Callers              []runtime.DurableTaskCallerView `json:"callers"`
	Tasks                []runtime.DurableTaskView       `json:"tasks"`
	TaskCount            int                             `json:"taskCount"`
	LiveTaskCount        int                             `json:"liveTaskCount"`
	SubagentTaskCount    int                             `json:"subagentTaskCount"`
	LiveSubagentCount    int                             `json:"liveSubagentCount"`
	NamedCount           int                             `json:"namedCount"`
	UnsettledSubmissions int                             `json:"unsettledSubmissions"`
}

func TestP4SubagentsTasksLiveTransitionsAndErrors(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// 1. Unavailable session (no runtime attached) is distinguished from an empty session
	// and never fabricates helper tasks on GET.
	noRtSrv, err := New(Config{Host: "127.0.0.1", Port: 0, CWD: t.TempDir(), HomeDir: t.TempDir()})
	if err != nil {
		t.Fatalf("server.New (no runtime): %v", err)
	}
	rec := httptest.NewRecorder()
	noRtSrv.Handler().ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/p4/subagents/tasks", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/p4/subagents/tasks (no runtime) = %d body=%s", rec.Code, rec.Body.String())
	}
	var unavail subagentsTasksResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &unavail); err != nil {
		t.Fatalf("unmarshal unavailable response: %v", err)
	}
	wantMessageCount := len(subagents.CatalogKeys())
	if wantMessageCount == 0 {
		t.Fatal("expected non-empty subagents message catalog")
	}
	if unavail.SessionAvailable || unavail.Plugin != "pi.subagents" || unavail.ToolName != "subagent" || unavail.MessageCount != wantMessageCount || unavail.TaskCount != 0 || len(unavail.Tasks) != 0 || len(unavail.Callers) != 0 || unavail.HostTopLevel != nil {
		t.Fatalf("unexpected unavailable session response: %+v", unavail)
	}

	// 2. Active empty Durable session: sessionAvailable=true, zero tasks, zero fabricated helpers.
	sleepUntilQuiet := func(ctx context.Context, _ durable.RunningTask[subagents.CarrierInput, subagents.CarrierState, *subagents.Outcome], rt subagents.CarrierRuntime) error {
		return rt.Commit(ctx, func(_ durable.Tx, _ durable.RunningTask[subagents.CarrierInput, subagents.CarrierState, *subagents.Outcome]) (*durable.NextTaskState[subagents.CarrierState, *subagents.Outcome], error) {
			return &durable.NextTaskState[subagents.CarrierState, *subagents.Outcome]{
				Status:     durable.TaskSleeping,
				Checkpoint: &subagents.CarrierState{Phase: "deliver"},
				Signals:    []durable.SignalKey{subagents.Quiet.Key(subagents.QuietKey)},
			}, nil
		})
	}
	carrierDef := durable.DefineTask(durable.TaskDefinition[subagents.CarrierInput, subagents.CarrierState, *subagents.Outcome, struct{}]{
		Name:    subagents.PluginID("reporter"),
		Version: 3,
		Initial: func(in subagents.CarrierInput) subagents.CarrierState {
			if in.First {
				return subagents.CarrierState{Phase: "setup"}
			}
			return subagents.CarrierState{Phase: "deliver"}
		},
		Phases: map[string]durable.PhaseHandler[subagents.CarrierInput, subagents.CarrierState, *subagents.Outcome, struct{}]{
			"setup":   sleepUntilQuiet,
			"deliver": sleepUntilQuiet,
		},
		Abort: func(ctx context.Context, _ durable.RunningTask[subagents.CarrierInput, subagents.CarrierState, *subagents.Outcome], rt subagents.CarrierRuntime) error {
			return rt.Commit(ctx, func(_ durable.Tx, _ durable.RunningTask[subagents.CarrierInput, subagents.CarrierState, *subagents.Outcome]) (*durable.NextTaskState[subagents.CarrierState, *subagents.Outcome], error) {
				return &durable.NextTaskState[subagents.CarrierState, *subagents.Outcome]{
					Status:  durable.TaskTerminal,
					Outcome: &durable.TaskOutcome[*subagents.Outcome]{Status: durable.OutcomeAborted},
				}, nil
			})
		},
	})

	reg := durableharness.CreateRegistry()
	if err := reg.Install(&durable.Extension{
		Name:  "test.subagents",
		Tasks: []durable.AnyTask{subagents.Anchor.Erased(), carrierDef.Erased()},
	}); err != nil {
		t.Fatalf("install subagent tasks: %v", err)
	}

	rootDir := t.TempDir()
	workDir := filepath.Join(rootDir, "work")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}
	rt, err := runtime.Start(ctx, runtime.Options{
		Name:         "subagent-status-live",
		IsolatedRoot: rootDir,
		CWD:          workDir,
		DisableChord: true,
		Harness:      durableharness.HarnessOptions{Registry: reg},
	})
	if err != nil {
		t.Fatalf("runtime.Start: %v", err)
	}
	t.Cleanup(func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer closeCancel()
		_ = rt.Close(closeCtx)
	})

	srv, err := New(Config{Host: "127.0.0.1", Port: 0, CWD: workDir, IsolatedRoot: rootDir, Runtime: rt})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	h := srv.Handler()

	fetch := func(t *testing.T, target string) subagentsTasksResponse {
		t.Helper()
		r := httptest.NewRecorder()
		h.ServeHTTP(r, newLoopbackRequest(http.MethodGet, target, nil))
		if r.Code != http.StatusOK {
			t.Fatalf("GET %s = %d body=%s", target, r.Code, r.Body.String())
		}
		var out subagentsTasksResponse
		if err := json.Unmarshal(r.Body.Bytes(), &out); err != nil {
			t.Fatalf("unmarshal %s: %v", target, err)
		}
		return out
	}

	empty := fetch(t, "/api/p4/subagents/tasks")
	if !empty.SessionAvailable || empty.Scheduling == "" || empty.TaskCount != 0 || empty.LiveTaskCount != 0 || empty.SubagentTaskCount != 0 || empty.NamedCount != 0 || len(empty.Tasks) != 0 || len(empty.Callers) != 0 {
		t.Fatalf("unexpected empty active session response: %+v", empty)
	}

	// 3. Transition: create root conversation, Anchor task, task-owned child conversation,
	// and Carrier task in Durable storage.
	dh := rt.DurableHarness()
	rootConv, err := dh.Root(ctx, nil)
	if err != nil {
		t.Fatalf("dh.Root: %v", err)
	}
	rootID := rootConv.Id()
	rootIDStr := strconv.FormatInt(int64(rootID), 10)

	type spawned struct {
		anchor  durable.TaskId
		carrier durable.TaskId
		child   durable.ConversationId
	}
	made, err := durable.Commit(ctx, dh, func(tx durable.Tx) (spawned, error) {
		anchorID, err := durable.CreateTask(tx, subagents.Anchor, nil, durable.TaskOptions{
			Ownership:      durable.TaskOwnership{Kind: durable.TaskOwnedByConversation},
			ConversationId: &rootID,
			Background:     true,
		})
		if err != nil {
			return spawned{}, err
		}
		childRec, err := tx.CreateConversation(durable.CreateConversationOptions{
			Ownership: durable.ConversationOwnership{
				Kind:   durable.ConversationOwnedByTask,
				TaskId: anchorID,
			},
		})
		if err != nil {
			return spawned{}, err
		}
		firstInput := subagents.CarrierInput{
			To:    childRec.Id,
			Name:  "researcher",
			Text:  "Inspect live snapshot",
			First: true,
			Author: subagents.InputAuthor{
				Kind:         "conversation",
				Conversation: harness.ConversationKeyOf(rootID),
				Name:         "main",
				Main:         true,
			},
		}
		rawInput, err := durable.ToJsonValue(firstInput)
		if err != nil {
			return spawned{}, err
		}
		carrierID, err := tx.CreateTaskErased(carrierDef.Erased(), rawInput, durable.TaskOptions{
			Ownership: durable.TaskOwnership{
				Kind:   durable.TaskOwnedByTask,
				TaskId: anchorID,
			},
			ConversationId: &rootID,
		})
		if err != nil {
			return spawned{}, err
		}
		return spawned{anchor: anchorID, carrier: carrierID, child: childRec.Id}, nil
	})
	if err != nil {
		t.Fatalf("commit subagent spawn: %v", err)
	}
	childIDStr := strconv.FormatInt(int64(made.child), 10)
	anchorIDStr := strconv.FormatInt(int64(made.anchor), 10)
	carrierIDStr := strconv.FormatInt(int64(made.carrier), 10)

	afterSpawn := fetch(t, "/api/p4/subagents/tasks")
	if !afterSpawn.SessionAvailable || afterSpawn.TaskCount != 2 || afterSpawn.LiveTaskCount != 2 || afterSpawn.SubagentTaskCount != 2 || afterSpawn.LiveSubagentCount != 2 || afterSpawn.NamedCount != 1 {
		t.Fatalf("unexpected after-spawn counts: %+v", afterSpawn)
	}
	if len(afterSpawn.Callers) != 2 {
		t.Fatalf("expected 2 callers (root + child), got %+v", afterSpawn.Callers)
	}
	if afterSpawn.Callers[0].ConversationID != rootIDStr || !afterSpawn.Callers[0].TopLevel || afterSpawn.Callers[0].TaskCount != 2 {
		t.Fatalf("unexpected root caller: %+v", afterSpawn.Callers[0])
	}
	if afterSpawn.Callers[1].ConversationID != childIDStr || afterSpawn.Callers[1].TopLevel || afterSpawn.Callers[1].OwnerTaskID != anchorIDStr || afterSpawn.Callers[1].OwnerConversationID != rootIDStr {
		t.Fatalf("unexpected child caller: %+v", afterSpawn.Callers[1])
	}

	var foundAnchor, foundCarrier bool
	for _, task := range afterSpawn.Tasks {
		switch task.ID {
		case anchorIDStr:
			foundAnchor = true
			if !task.Subagent || !task.Background || !task.CallerTopLevel || len(task.OwnedConversations) != 1 || task.OwnedConversations[0] != childIDStr {
				t.Fatalf("unexpected anchor task view: %+v", task)
			}
		case carrierIDStr:
			foundCarrier = true
			if !task.Subagent || task.AgentName != "researcher" || task.TargetConversationID != childIDStr || task.OwnerTaskID != anchorIDStr || !task.First || !task.CallerTopLevel {
				t.Fatalf("unexpected carrier task view: %+v", task)
			}
		}
	}
	if !foundAnchor || !foundCarrier {
		t.Fatalf("missing expected tasks in %+v", afterSpawn.Tasks)
	}

	// 4. Caller selection distinguishes top-level root vs task-owned child, and rejects invalid/missing callers.
	byRoot := fetch(t, "/api/p4/subagents/tasks?conversationId="+rootIDStr)
	if byRoot.SelectedCaller == nil || byRoot.SelectedCaller.ConversationID != rootIDStr || !byRoot.SelectedCaller.TopLevel || byRoot.HostTopLevel == nil || !*byRoot.HostTopLevel || byRoot.TaskCount != 2 {
		t.Fatalf("unexpected root caller selection: %+v", byRoot)
	}
	byChild := fetch(t, "/api/p4/subagents/tasks?caller="+childIDStr)
	if byChild.SelectedCaller == nil || byChild.SelectedCaller.ConversationID != childIDStr || byChild.SelectedCaller.TopLevel || byChild.HostTopLevel == nil || *byChild.HostTopLevel || byChild.TaskCount != 0 {
		t.Fatalf("unexpected child caller selection: %+v", byChild)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/p4/subagents/tasks?conversationId=99999", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing conversationId status = %d, want 404", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/p4/subagents/tasks?conversationId=abc", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid conversationId status = %d, want 400", rec.Code)
	}

	// 5. Transition: child conversation creates its own carrier task, and first carrier aborts to terminal.
	childID := made.child
	replyCarrierID, err := durable.Commit(ctx, dh, func(tx durable.Tx) (durable.TaskId, error) {
		replyInput := subagents.CarrierInput{
			To:   rootID,
			Name: "main",
			Text: "Done checking",
			From: &childID,
			Author: subagents.InputAuthor{
				Kind:         "conversation",
				Conversation: harness.ConversationKeyOf(childID),
				Name:         "researcher",
			},
		}
		raw, err := durable.ToJsonValue(replyInput)
		if err != nil {
			return 0, err
		}
		return tx.CreateTaskErased(carrierDef.Erased(), raw, durable.TaskOptions{
			Ownership:      durable.TaskOwnership{Kind: durable.TaskOwnedByConversation},
			ConversationId: &childID,
			Background:     true,
		})
	})
	if err != nil {
		t.Fatalf("commit child carrier: %v", err)
	}
	if _, err := dh.AbortTask(ctx, made.carrier); err != nil {
		t.Fatalf("AbortTask(%d): %v", made.carrier, err)
	}
	if _, err := dh.WaitForTask(ctx, made.carrier); err != nil {
		t.Fatalf("WaitForTask(%d): %v", made.carrier, err)
	}

	childAfter := fetch(t, "/api/p4/subagents/tasks?conversationId="+childIDStr)
	if childAfter.TaskCount != 1 || childAfter.LiveTaskCount != 1 || childAfter.Tasks[0].ID != strconv.FormatInt(int64(replyCarrierID), 10) || childAfter.Tasks[0].CallerTopLevel {
		t.Fatalf("unexpected child caller tasks after send: %+v", childAfter)
	}

	rootAfter := fetch(t, "/api/p4/subagents/tasks?conversationId="+rootIDStr)
	var sawTerminalCarrier bool
	for _, task := range rootAfter.Tasks {
		if task.ID == carrierIDStr {
			sawTerminalCarrier = true
			if task.Status != string(durable.TaskTerminal) || task.Outcome != string(durable.OutcomeAborted) {
				t.Fatalf("expected aborted terminal carrier, got %+v", task)
			}
		}
	}
	if !sawTerminalCarrier || rootAfter.LiveTaskCount >= afterSpawn.LiveTaskCount {
		t.Fatalf("expected live task count transition after abort, before=%d after=%+v", afterSpawn.LiveTaskCount, rootAfter)
	}

	// 6. Read error propagation: closing the underlying Durable harness while runtime stays
	// attached must propagate a 500 error instead of returning empty or unavailable.
	if err := dh.Close(ctx); err != nil {
		t.Fatalf("dh.Close: %v", err)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/p4/subagents/tasks", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("GET /api/p4/subagents/tasks after harness close = %d body=%s, want 500", rec.Code, rec.Body.String())
	}
}

func TestP4SignInSummaryLiveTransitionsAndCallerVisibility(t *testing.T) {
	ts, srv, _, _ := setupSkinExtrasTestServer(t, false)
	rt := srv.cfg.Runtime
	client := rt.SignInsClient()
	if client == nil {
		t.Skip("sign-ins client unavailable in this environment")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	ownerID := rt.ThingsWorld().MachineOwner()
	if ownerID == "" {
		t.Fatal("expected non-empty MachineOwner")
	}

	type summaryResp struct {
		Plugin        string `json:"plugin"`
		Available     bool   `json:"available"`
		Scope         string `json:"scope"`
		CountedPeople int    `json:"countedPeople"`
		ActiveSignIns int    `json:"activeSignIns"`
		TokensExposed bool   `json:"tokensExposed"`
	}

	fetch := func(t *testing.T, bearer string, forbidden ...string) summaryResp {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/p4/sign-in/summary", nil)
		if err != nil {
			t.Fatal(err)
		}
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		res, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("GET /api/p4/sign-in/summary = %d, want 200", res.StatusCode)
		}
		var raw map[string]any
		var out summaryResp
		dec := json.NewDecoder(res.Body)
		if err := dec.Decode(&raw); err != nil {
			t.Fatalf("decode summary: %v", err)
		}
		bodyBytes, _ := json.Marshal(raw)
		bodyStr := string(bodyBytes)
		for _, needle := range forbidden {
			if needle != "" && strings.Contains(bodyStr, needle) {
				t.Fatalf("sign-in summary leaked %q in %s", needle, bodyStr)
			}
		}
		if err := json.Unmarshal(bodyBytes, &out); err != nil {
			t.Fatalf("unmarshal summary: %v", err)
		}
		if out.TokensExposed {
			t.Fatalf("tokensExposed must be false: %+v", out)
		}
		return out
	}

	// 1. Initial empty sign-in store: owner sees available=true, scope="all", 0/0.
	initial := fetch(t, "", ownerID)
	if !initial.Available || initial.Scope != "all" || initial.CountedPeople != 0 || initial.ActiveSignIns != 0 {
		t.Fatalf("unexpected initial sign-in summary: %+v", initial)
	}

	// 2. Issue owner sign-in and a non-owner person's sign-in; verify aggregate transitions
	// and that non-owner only sees their own count and zero identities or credentials.
	ownerIssued, err := client.Issue(ctx, ownerID, "Owner", "test.provider", "sub-owner-1", "Laptop", signin.KindDevice)
	if err != nil {
		t.Fatalf("issue owner sign-in: %v", err)
	}
	aliceID := "person-alice-summary"
	aliceIssued1, err := client.Issue(ctx, aliceID, "Alice", "test.provider", "sub-alice-1", "Phone", signin.KindDevice)
	if err != nil {
		t.Fatalf("issue alice sign-in 1: %v", err)
	}

	secrets := []string{
		ownerID, aliceID, "Owner", "Alice",
		"sub-owner-1", "sub-alice-1",
		ownerIssued.Token, aliceIssued1.Token,
		string(ownerIssued.SignIn), string(aliceIssued1.SignIn),
	}

	ownerView1 := fetch(t, ownerIssued.Token, secrets...)
	if !ownerView1.Available || ownerView1.Scope != "all" || ownerView1.CountedPeople != 2 || ownerView1.ActiveSignIns != 2 {
		t.Fatalf("owner view after 2 issues = %+v, want countedPeople=2 activeSignIns=2", ownerView1)
	}
	aliceView1 := fetch(t, aliceIssued1.Token, secrets...)
	if !aliceView1.Available || aliceView1.Scope != "self" || aliceView1.CountedPeople != 1 || aliceView1.ActiveSignIns != 1 {
		t.Fatalf("alice view after 1 issue = %+v, want scope=self countedPeople=1 activeSignIns=1", aliceView1)
	}

	// 3. Issue a second sign-in for Alice, then revoke all of Alice's sign-ins; verify transitions.
	aliceIssued2, err := client.Issue(ctx, aliceID, "Alice", "test.provider", "sub-alice-2", "Tablet", signin.KindDevice)
	if err != nil {
		t.Fatalf("issue alice sign-in 2: %v", err)
	}
	secrets = append(secrets, "sub-alice-2", aliceIssued2.Token, string(aliceIssued2.SignIn))

	ownerView2 := fetch(t, ownerIssued.Token, secrets...)
	if ownerView2.CountedPeople != 2 || ownerView2.ActiveSignIns != 3 {
		t.Fatalf("owner view after 3rd issue = %+v, want countedPeople=2 activeSignIns=3", ownerView2)
	}
	aliceView2 := fetch(t, aliceIssued1.Token, secrets...)
	if aliceView2.Scope != "self" || aliceView2.CountedPeople != 1 || aliceView2.ActiveSignIns != 2 {
		t.Fatalf("alice view after 2nd alice issue = %+v, want scope=self countedPeople=1 activeSignIns=2", aliceView2)
	}

	if err := client.RevokeOf(ctx, []string{aliceID}); err != nil {
		t.Fatalf("RevokeOf(alice): %v", err)
	}
	ownerView3 := fetch(t, ownerIssued.Token, secrets...)
	if ownerView3.CountedPeople != 1 || ownerView3.ActiveSignIns != 1 {
		t.Fatalf("owner view after revoking alice = %+v, want countedPeople=1 activeSignIns=1", ownerView3)
	}
}
