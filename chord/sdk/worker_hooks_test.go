// SPDX-License-Identifier: MIT

package sdk

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/link"
	"github.com/Pi-in-Go/PiG/chord/next/state"
)

func TestWorkerHooksSDKTokensMatchUpstreamNames(t *testing.T) {
	tokens := []struct {
		name    string
		got     string
		version int
	}{
		{WorkerRunnersRegistryName, WorkerRunners.Name, WorkerRunners.Version},
		{WorkerRunnerWrapsRegistryName, WorkerRunnerWraps.Name, WorkerRunnerWraps.Version},
		{SessionDeliveriesRegistryName, SessionDeliveries.Name, SessionDeliveries.Version},
		{WorkerBusyRegistryName, WorkerBusy.Name, WorkerBusy.Version},
	}
	for _, tc := range tokens {
		if tc.got != tc.name || tc.version != 1 {
			t.Errorf("token = %q v%d, want %q v1", tc.got, tc.version, tc.name)
		}
	}
	if WorkerRunners.Kind != "registry" {
		t.Errorf("kind = %q, want registry", WorkerRunners.Kind)
	}
	for name, want := range map[string]string{
		RequestSettledSignalName:    "pi.things.request-settled",
		SubmissionSettledSignalName: "pi.submission-settled",
		WorkerWakeHookName:          "pi.worker.wake",
		WorkerRunnerInnerHookName:   "pi.worker.runner-inner",
	} {
		if name != want {
			t.Errorf("signal/hook name = %q, want %q", name, want)
		}
	}
}

type sdkFakeWorkerRunner struct{}

func (sdkFakeWorkerRunner) Start(context.Context, contracts.Address) (StartedWorker, error) {
	return StartedWorker{}, nil
}
func (sdkFakeWorkerRunner) Stop(context.Context, string) error   { return nil }
func (sdkFakeWorkerRunner) Retry(string)                         {}
func (sdkFakeWorkerRunner) Remove(context.Context, string) error { return nil }
func (sdkFakeWorkerRunner) Stored(context.Context) ([]string, error) {
	return []string{"s1"}, nil
}
func (sdkFakeWorkerRunner) State() map[string]WorkerState {
	return map[string]WorkerState{"s1": {Status: "running", PID: 42}}
}
func (sdkFakeWorkerRunner) PIDs() []int { return []int{42} }
func (sdkFakeWorkerRunner) Reload(context.Context) (WorkerReloadResult, error) {
	return WorkerReloadResult{Hosts: []WorkerAppliedHost{{Kind: "reloaded", Host: "s1"}}}, nil
}

type sdkFakeSessionDelivery struct {
	mu       sync.Mutex
	sessions []string
	delivery any
}

func (d *sdkFakeSessionDelivery) Deliver(_ context.Context, session string, delivery any) (SessionDeliveryResult, error) {
	d.mu.Lock()
	d.sessions = append(d.sessions, session)
	d.delivery = delivery
	d.mu.Unlock()
	return SessionDeliveryResult{Kind: "delivered", Entry: "entry-1"}, nil
}

func (d *sdkFakeSessionDelivery) Main(_ context.Context, session string) (SessionDeliveryResult, error) {
	return SessionDeliveryResult{Kind: "main", Conversation: "conv-" + session}, nil
}

func TestWorkerHooksSDKRegistriesStreamThroughHooksPluginBridge(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	delivery := &sdkFakeSessionDelivery{}
	facet := DefineFacet(func(_ FacetHost, self FacetSelf) error {
		if err := self.Contribute(WorkerRunners, WorkerRunner(sdkFakeWorkerRunner{})); err != nil {
			return err
		}
		if err := self.Contribute(WorkerRunnerWraps, WorkerRunnerWrap(func(inner WorkerRunner) WorkerRunner { return inner })); err != nil {
			return err
		}
		if err := self.Contribute(SessionDeliveries, SessionDelivery(delivery)); err != nil {
			return err
		}
		return self.Contribute(WorkerBusy, WorkerBusyCount(2))
	})

	hostR, pluginW := io.Pipe()
	pluginR, hostW := io.Pipe()
	parentLink := NewStreamLink(hostR, hostW)
	pluginLink := NewStreamLink(pluginR, pluginW)

	pluginAddr := GoPluginAddress("sdk-worker-hooks")
	pluginHost, err := host.CreateHost(host.HostOptions{
		Address:   &pluginAddr,
		Principal: GoPluginPrincipal("sdk-worker-hooks"),
	})
	if err != nil {
		t.Fatalf("CreateHost(plugin): %v", err)
	}
	if report, err := pluginHost.Load([]host.HostFacet{
		{Name: "sdk.workerhooks", Facet: facet},
		{Name: "pi.hooks.plugin", Facet: HooksBridgeFacet()},
	}, ctx); err != nil || len(report.Failed) > 0 {
		t.Fatalf("pluginHost.Load: %v %v", err, report.Failed)
	}
	connectDone := make(chan error, 1)
	go func() {
		connectDone <- pluginHost.Connect(pluginLink, host.LinkOptions{
			Principal: HostPrincipal(),
			Trusted:   true,
			Codec:     link.BinaryCodec,
		}, ctx)
	}()

	serverKind, err := contracts.NewHostKind("test-roam-host")
	if err != nil {
		t.Fatal(err)
	}
	serverAddr := serverKind.Address(nil)
	parent, err := host.CreateHost(host.HostOptions{
		Address:   &serverAddr,
		Principal: HostPrincipal(),
	})
	if err != nil {
		t.Fatalf("CreateHost(parent): %v", err)
	}
	if _, err := parent.Route(GoPluginHostKind(), host.RouteOptions{
		Authorize: func(data.Principal, contracts.Address) (bool, error) { return true, nil },
		Resolve: func(contracts.Address, context.Context) (host.ResolvedLink, error) {
			return host.ResolvedLink{
				Link:      parentLink,
				Principal: GoPluginPrincipal("sdk-worker-hooks"),
				Trusted:   true,
				Codec:     link.BinaryCodec,
			}, nil
		},
	}, ctx); err != nil {
		t.Fatalf("parent.Route: %v", err)
	}
	if _, err := parent.Load(nil, ctx); err != nil {
		t.Fatalf("parent.Load: %v", err)
	}
	ref, err := parent.Get(ctx, HooksPluginBridgeContract(), delta.JsonObjectOf("plugin", "sdk-worker-hooks"), host.GetOptions{})
	if err != nil {
		t.Fatalf("parent.Get(pi.hooks.plugin): %v", err)
	}
	defer ref.Release()

	entriesVal, err := ref.Member("entries").Value()
	if err != nil {
		t.Fatalf("entries.Value: %v", err)
	}
	entries, ok := entriesVal.(*delta.JsonObject)
	if !ok || entries == nil {
		t.Fatalf("entries = %T, want object", entriesVal)
	}
	entryList := func(hook string) []any {
		arr, _ := entries.Value(hook).([]any)
		if len(arr) == 0 {
			t.Fatalf("entries[%s] empty", hook)
		}
		return arr
	}
	entryOf := func(hook string) (*delta.JsonObject, string) {
		obj, ok := entryList(hook)[0].(*delta.JsonObject)
		if !ok || obj == nil {
			t.Fatalf("entry %s = %T", hook, entryList(hook)[0])
		}
		id, _ := obj.Value("contribId").(string)
		return obj, id
	}
	_, _ = entryOf(WorkerRunnersRegistryName)
	wrapEntry, _ := entryOf(WorkerRunnerWrapsRegistryName)
	if got := slotsOf(wrapEntry); got != "[run]" {
		t.Fatalf("wrap slots = %s, want [run]", got)
	}
	deliveryEntry, deliveryID := entryOf(SessionDeliveriesRegistryName)
	if got := slotsOf(deliveryEntry); got != "[deliver main]" {
		t.Fatalf("delivery slots = %s, want [deliver main]", got)
	}
	busyEntry, _ := entryOf(WorkerBusyRegistryName)
	if got, _ := busyEntry.Value("value").(float64); got != 2 {
		t.Fatalf("busy value = %v, want 2", busyEntry.Value("value"))
	}

	res, err := ref.Call("invoke", delta.JsonObjectOf(
		"hook", SessionDeliveriesRegistryName,
		"contribId", deliveryID,
		"slot", "deliver",
		"args", delta.JsonObjectOf("session", "s1", "delivery", delta.JsonObjectOf("kind", "card")),
	), ctx)
	if err != nil {
		t.Fatalf("invoke deliver: %v", err)
	}
	resObj, _ := res.(*delta.JsonObject)
	if resObj == nil {
		t.Fatalf("deliver result = %T, want object", res)
	}
	if kind, _ := resObj.Value("kind").(string); kind != "delivered" {
		t.Fatalf("deliver result kind = %q", kind)
	}
	if entry, _ := resObj.Value("entry").(string); entry != "entry-1" {
		t.Fatalf("deliver result entry = %q", entry)
	}
	delivery.mu.Lock()
	gotDelivery := delivery.sessions
	gotPayload := delivery.delivery
	delivery.mu.Unlock()
	if len(gotDelivery) != 1 || gotDelivery[0] != "s1" {
		t.Fatalf("delivered sessions = %v", gotDelivery)
	}
	payload, _ := gotPayload.(map[string]any)
	if payload["kind"] != "card" {
		t.Fatalf("delivered payload = %v", gotPayload)
	}

	mainRes, err := ref.Call("invoke", delta.JsonObjectOf(
		"hook", SessionDeliveriesRegistryName,
		"contribId", deliveryID,
		"slot", "main",
		"args", delta.JsonObjectOf("session", "s1"),
	), ctx)
	if err != nil {
		t.Fatalf("invoke main: %v", err)
	}
	if conv, _ := mainRes.(*delta.JsonObject).Value("conversation").(string); conv != "conv-s1" {
		t.Fatalf("main conversation = %q", conv)
	}

	runnerEntry, runnerID := entryOf(WorkerRunnersRegistryName)
	slots := slotsOf(runnerEntry)
	for _, want := range []string{"start", "stop", "reload", "state", "pids"} {
		if !strings.Contains(slots, want) {
			t.Fatalf("runner slots %s missing %q", slots, want)
		}
	}
	stateRes, err := ref.Call("invoke", delta.JsonObjectOf(
		"hook", WorkerRunnersRegistryName,
		"contribId", runnerID,
		"slot", "state",
		"args", delta.JsonObjectOf(),
	), ctx)
	if err != nil {
		t.Fatalf("invoke runner state: %v", err)
	}
	stateObj, _ := stateRes.(*delta.JsonObject)
	runnerState, _ := stateObj.Value("s1").(*delta.JsonObject)
	if runnerState == nil {
		t.Fatalf("runner state = %v", stateRes)
	}
	if pid, _ := runnerState.Value("pid").(float64); pid != 42 {
		t.Fatalf("runner pid = %v, want 42", runnerState.Value("pid"))
	}
	startRes, err := ref.Call("invoke", delta.JsonObjectOf(
		"hook", WorkerRunnersRegistryName,
		"contribId", runnerID,
		"slot", "start",
		"args", delta.JsonObjectOf("kind", "session", "key", "s1", "params", delta.JsonObjectOf("session", "s1")),
	), ctx)
	if err != nil {
		t.Fatalf("invoke runner start: %v", err)
	}
	if startObj, _ := startRes.(*delta.JsonObject); startObj == nil || startObj.Value("refused") != false {
		t.Fatalf("runner start = %v, want refused false", startRes)
	}

	if _, err := ref.Call("invoke", delta.JsonObjectOf(
		"hook", WorkerRunnersRegistryName,
		"contribId", runnerID,
		"slot", "missing",
		"args", delta.JsonObjectOf(),
	), ctx); err == nil {
		t.Fatal("missing slot succeeded")
	}

	cancel()
	ref.Release()
	_ = pluginHost.Close(context.Background())
	_ = parent.Close(context.Background())
	select {
	case <-connectDone:
	case <-time.After(time.Second):
	}
}

type sdkWrapTestRunner struct {
	WorkerRunner
	mu    *sync.Mutex
	order *[]string
}

func (r *sdkWrapTestRunner) State() map[string]WorkerState {
	r.mu.Lock()
	*r.order = append(*r.order, "outer")
	r.mu.Unlock()
	state := r.WorkerRunner.State()
	r.mu.Lock()
	*r.order = append(*r.order, "outer-return")
	r.mu.Unlock()
	return state
}

func (r *sdkWrapTestRunner) Start(ctx context.Context, address contracts.Address) (StartedWorker, error) {
	r.mu.Lock()
	*r.order = append(*r.order, "outer-start")
	r.mu.Unlock()
	started, err := r.WorkerRunner.Start(ctx, address)
	r.mu.Lock()
	*r.order = append(*r.order, "outer-start-return")
	r.mu.Unlock()
	return started, err
}

func TestWorkerHooksSDKGoWrapReceivesAndInvokesInner(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var mu sync.Mutex
	var order []string
	var gotHook, gotToken, gotMethod string
	var gotArgs *delta.JsonObject
	var gotStartKind, gotStartKey string

	hostR, pluginW := io.Pipe()
	pluginR, hostW := io.Pipe()
	parentLink := NewStreamLink(hostR, hostW)

	wrapper := DefineFacet(func(_ FacetHost, self FacetSelf) error {
		return self.Contribute(WorkerRunnerWraps, WorkerRunnerWrap(func(inner WorkerRunner) WorkerRunner {
			return &sdkWrapTestRunner{WorkerRunner: inner, mu: &mu, order: &order}
		}))
	})
	runErr := make(chan error, 1)
	go func() {
		runErr <- RunIO(ctx, Plugin{Manifest: Manifest{Name: "sdk-workerwrap", Version: "0.1.0"}, Facet: wrapper}, pluginR, pluginW)
	}()

	parentAddr := GoPluginParentHostKind().Address(nil)
	parent, err := host.CreateHost(host.HostOptions{
		Address:   &parentAddr,
		Principal: HostPrincipal(),
		OnError:   func(e host.HostError) { t.Logf("parent host error: %+v", e) },
	})
	if err != nil {
		t.Fatalf("CreateHost(parent): %v", err)
	}
	t.Cleanup(func() { _ = parent.Close(context.Background()) })

	if _, err := parent.Route(GoPluginHostKind(), host.RouteOptions{
		Authorize: func(data.Principal, contracts.Address) (bool, error) { return true, nil },
		Resolve: func(contracts.Address, context.Context) (host.ResolvedLink, error) {
			return host.ResolvedLink{
				Link:      parentLink,
				Principal: GoPluginPrincipal("sdk-workerwrap"),
				Trusted:   true,
				Codec:     link.BinaryCodec,
			}, nil
		},
	}, ctx); err != nil {
		t.Fatalf("parent.Route: %v", err)
	}

	hostContract, err := HooksHostBridgeContract(nil)
	if err != nil {
		t.Fatalf("HooksHostBridgeContract: %v", err)
	}
	hostBridge := host.HostFacet{
		Name: "pi.hooks.host",
		Facet: DefineFacet(func(fh FacetHost, _ FacetSelf) error {
			return fh.Serve(hostContract, host.AdmittedFactory(func(_ *delta.JsonObject, _ data.Principal, _ host.AdmittedValue, _ host.Self) (contracts.MembersImplementation, error) {
				return contracts.MembersImplementation{
					State: map[string]chord.Watchable[delta.JsonValue]{
						"snapshots": Constant(delta.JsonObjectOf()),
					},
					Methods: map[string]contracts.MethodFunction{
						"call": func(raw delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
							obj, _ := raw.(*delta.JsonObject)
							params, _ := obj.Value("params").(*delta.JsonObject)
							args, _ := obj.Value("args").(*delta.JsonObject)
							mu.Lock()
							gotHook, _ = obj.Value("hook").(string)
							gotMethod, _ = params.Value("method").(string)
							if callMethod, _ := obj.Value("method").(string); callMethod != "call" {
								mu.Unlock()
								return nil, fmt.Errorf("inner call method = %q, want call", callMethod)
							}
							gotToken, _ = params.Value("token").(string)
							gotArgs = args
							if gotMethod == "start" {
								gotStartKind, _ = args.Value("kind").(string)
								gotStartKey, _ = args.Value("key").(string)
							}
							order = append(order, "base")
							mu.Unlock()
							if gotMethodForReply, _ := params.Value("method").(string); gotMethodForReply == "start" {
								return delta.JsonObjectOf(
									"started", true,
									"token", "worker-1",
									"refused", false,
								), nil
							}
							return delta.JsonObjectOf("s1", delta.JsonObjectOf("status", "running")), nil
						},
					},
				}, nil
			}), ServeOptions{
				Admit: func(_ *delta.JsonObject, principal data.Principal, _ host.AdmitSelf) (chord.Watchable[delta.JsonValue], error) {
					if principal != nil {
						if kind, _ := principal.Value("kind").(string); kind == "go-plugin" {
							return host.Expose(state.NewConstant(host.Allow(delta.JsonObjectOf()))), nil
						}
					}
					return host.Expose(state.NewConstant(host.Deny("go-plugin principal required"))), nil
				},
			})
		}),
	}
	if _, err := parent.Load([]host.HostFacet{hostBridge}, ctx); err != nil {
		t.Fatalf("parent.Load: %v", err)
	}

	ref, err := parent.Get(ctx, HooksPluginBridgeContract(), delta.JsonObjectOf("plugin", "sdk-workerwrap"), host.GetOptions{})
	if err != nil {
		t.Fatalf("Get(pi.hooks.plugin): %v", err)
	}
	defer ref.Release()
	entriesVal, err := ref.Member("entries").Value()
	if err != nil {
		t.Fatalf("entries.Value: %v", err)
	}
	entries, _ := entriesVal.(*delta.JsonObject)
	arr, _ := entries.Value(WorkerRunnerWrapsRegistryName).([]any)
	if len(arr) != 1 {
		t.Fatalf("wrap entries = %v, want 1", arr)
	}
	entryObj, _ := arr[0].(*delta.JsonObject)
	contribID, _ := entryObj.Value("contribId").(string)

	res, err := ref.Call("invoke", delta.JsonObjectOf(
		"hook", WorkerRunnerWrapsRegistryName,
		"contribId", contribID,
		"slot", "run",
		"args", delta.JsonObjectOf("inner", "tok-1", "method", "state", "args", delta.JsonObjectOf()),
	), ctx)
	if err != nil {
		t.Fatalf("invoke wrap run: %v", err)
	}
	resObj, _ := res.(*delta.JsonObject)
	stateObj, _ := resObj.Value("s1").(*delta.JsonObject)
	if stateObj == nil || stateObj.Value("status") != "running" {
		t.Fatalf("wrap result = %v, want s1 running from base", res)
	}
	mu.Lock()
	gotOrder := append([]string(nil), order...)
	h, method, token := gotHook, gotMethod, gotToken
	args := gotArgs
	mu.Unlock()
	if got := strings.Join(gotOrder, ">"); got != "outer>base>outer-return" {
		t.Fatalf("wrap order = %s, want outer>base>outer-return", got)
	}
	if h != WorkerRunnerInnerHookName || method != "state" || token != "tok-1" {
		t.Fatalf("inner call = hook %q method %q token %q", h, method, token)
	}
	if args == nil || len(args.Keys()) != 0 {
		t.Fatalf("inner contract args = %v, want empty (params carry token+method)", args)
	}

	// A Go wrap passes start through and returns the inner start result intact.
	mu.Lock()
	order = nil
	gotStartKind, gotStartKey = "", ""
	mu.Unlock()
	startArgs := delta.JsonObjectOf("kind", "session", "key", "s1", "params", delta.JsonObjectOf("session", "s1"))
	startRes, err := ref.Call("invoke", delta.JsonObjectOf(
		"hook", WorkerRunnerWrapsRegistryName,
		"contribId", contribID,
		"slot", "run",
		"args", delta.JsonObjectOf("inner", "tok-start", "method", "start", "args", startArgs),
	), ctx)
	if err != nil {
		t.Fatalf("invoke wrap start: %v", err)
	}
	startObj, _ := startRes.(*delta.JsonObject)
	if startObj == nil || startObj.Value("started") != true || startObj.Value("token") != "worker-1" || startObj.Value("refused") != false {
		t.Fatalf("wrap start result = %v, want inner start result unchanged", startRes)
	}
	mu.Lock()
	gotStartOrder := append([]string(nil), order...)
	startMethod, startToken := gotMethod, gotToken
	startKind, startKey := gotStartKind, gotStartKey
	mu.Unlock()
	if got := strings.Join(gotStartOrder, ">"); got != "outer-start>base>outer-start-return" {
		t.Fatalf("start order = %s, want outer-start>base>outer-start-return", got)
	}
	if startMethod != "start" || startToken != "tok-start" || startKind != "session" || startKey != "s1" {
		t.Fatalf("inner start call = method %q token %q kind %q key %q", startMethod, startToken, startKind, startKey)
	}

	cancel()
	ref.Release()
	select {
	case <-runErr:
	case <-time.After(time.Second):
	}
}

func TestWorkerHooksSDKHostBridgeClientPassesParams(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	hostR, pluginW := io.Pipe()
	pluginR, hostW := io.Pipe()
	parentLink := NewStreamLink(hostR, hostW)

	probe := DefineFacet(func(_ FacetHost, self FacetSelf) error {
		return self.Contribute(Http, HTTPContribution{Routes: []HTTPRoute{{
			Key:    "GET /probe",
			Public: true,
			Handler: func(ctx context.Context, _ HTTPRequest) (HTTPResponse, error) {
				hostCtx, ok := ctx.(host.Ctx)
				if !ok {
					return HTTPResponse{}, fmt.Errorf("not a host context")
				}
				contract, err := HooksHostBridgeContract(nil)
				if err != nil {
					return HTTPResponse{}, err
				}
				ref, err := hostCtx.Get(contract, delta.JsonObjectOf(), host.GetOptions{})
				if err != nil {
					return HTTPResponse{}, err
				}
				defer ref.Release()
				client := &HostBridgeClient{ref: ref}
				if _, err := client.RequestSettled(ctx, "req-7"); err != nil {
					return HTTPResponse{}, err
				}
				if _, err := client.SubmissionSettled(ctx, "key-9"); err != nil {
					return HTTPResponse{}, err
				}
				if _, err := client.WorkerWake(ctx); err != nil {
					return HTTPResponse{}, err
				}
				return HTTPResponse{Kind: "json", Status: 200, Value: delta.JsonObjectOf("ok", true)}, nil
			},
		}}})
	})
	runErr := make(chan error, 1)
	go func() {
		runErr <- RunIO(ctx, Plugin{Manifest: Manifest{Name: "sdk-params", Version: "0.1.0"}, Facet: probe}, pluginR, pluginW)
	}()

	var mu sync.Mutex
	type callRecord struct {
		hook, method string
		params, args *delta.JsonObject
	}
	var calls []callRecord
	hostContract, err := HooksHostBridgeContract(nil)
	if err != nil {
		t.Fatalf("HooksHostBridgeContract: %v", err)
	}
	parentAddr := GoPluginParentHostKind().Address(nil)
	parent, err := host.CreateHost(host.HostOptions{
		Address:   &parentAddr,
		Principal: HostPrincipal(),
		OnError:   func(e host.HostError) { t.Logf("parent host error: %+v", e) },
	})
	if err != nil {
		t.Fatalf("CreateHost(parent): %v", err)
	}
	t.Cleanup(func() { _ = parent.Close(context.Background()) })
	if _, err := parent.Route(GoPluginHostKind(), host.RouteOptions{
		Authorize: func(data.Principal, contracts.Address) (bool, error) { return true, nil },
		Resolve: func(contracts.Address, context.Context) (host.ResolvedLink, error) {
			return host.ResolvedLink{
				Link:      parentLink,
				Principal: GoPluginPrincipal("sdk-params"),
				Trusted:   true,
				Codec:     link.BinaryCodec,
			}, nil
		},
	}, ctx); err != nil {
		t.Fatalf("parent.Route: %v", err)
	}
	hostBridge := host.HostFacet{
		Name: "pi.hooks.host",
		Facet: DefineFacet(func(fh FacetHost, _ FacetSelf) error {
			return fh.Serve(hostContract, host.AdmittedFactory(func(_ *delta.JsonObject, _ data.Principal, _ host.AdmittedValue, _ host.Self) (contracts.MembersImplementation, error) {
				return contracts.MembersImplementation{
					State: map[string]chord.Watchable[delta.JsonValue]{
						"snapshots": Constant(delta.JsonObjectOf()),
					},
					Methods: map[string]contracts.MethodFunction{
						"call": func(raw delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
							obj, _ := raw.(*delta.JsonObject)
							hook, _ := obj.Value("hook").(string)
							method, _ := obj.Value("method").(string)
							params, _ := obj.Value("params").(*delta.JsonObject)
							args, _ := obj.Value("args").(*delta.JsonObject)
							mu.Lock()
							calls = append(calls, callRecord{hook: hook, method: method, params: params, args: args})
							mu.Unlock()
							switch hook {
							case RequestSettledSignalName:
								return delta.JsonObjectOf("status", "resolved"), nil
							case SubmissionSettledSignalName:
								return delta.JsonObjectOf("id", float64(1), "type", "input", "status", "done"), nil
							case WorkerWakeHookName:
								return delta.JsonObjectOf("active", false), nil
							default:
								return nil, fmt.Errorf("unknown hook %q", hook)
							}
						},
					},
				}, nil
			}), ServeOptions{
				Admit: func(_ *delta.JsonObject, principal data.Principal, _ host.AdmitSelf) (chord.Watchable[delta.JsonValue], error) {
					if principal != nil {
						if kind, _ := principal.Value("kind").(string); kind == "go-plugin" {
							return host.Expose(state.NewConstant(host.Allow(delta.JsonObjectOf()))), nil
						}
					}
					return host.Expose(state.NewConstant(host.Deny("go-plugin principal required"))), nil
				},
			})
		}),
	}
	if _, err := parent.Load([]host.HostFacet{hostBridge}, ctx); err != nil {
		t.Fatalf("parent.Load: %v", err)
	}
	ref, err := parent.Get(ctx, HooksPluginBridgeContract(), delta.JsonObjectOf("plugin", "sdk-params"), host.GetOptions{})
	if err != nil {
		t.Fatalf("Get(pi.hooks.plugin): %v", err)
	}
	defer ref.Release()
	entriesVal, err := ref.Member("entries").Value()
	if err != nil {
		t.Fatalf("entries.Value: %v", err)
	}
	entries, _ := entriesVal.(*delta.JsonObject)
	httpEntries, _ := entries.Value(HttpRegistryName).([]any)
	if len(httpEntries) != 1 {
		t.Fatalf("http entries = %v, want 1", httpEntries)
	}
	entryObj, _ := httpEntries[0].(*delta.JsonObject)
	contribID, _ := entryObj.Value("contribId").(string)
	res, err := ref.Call("invoke", delta.JsonObjectOf(
		"hook", HttpRegistryName,
		"contribId", contribID,
		"slot", "GET /probe",
		"args", delta.JsonObjectOf("method", "GET", "path", "/probe"),
	), ctx)
	if err != nil {
		t.Fatalf("invoke probe: %v", err)
	}
	resObj, _ := res.(*delta.JsonObject)
	if resObj == nil {
		t.Fatalf("probe response = %v", res)
	}
	valObj, _ := resObj.Value("value").(*delta.JsonObject)
	if resObj.Value("kind") != "json" || valObj == nil || valObj.Value("ok") != true {
		t.Fatalf("probe response = %v", res)
	}
	mu.Lock()
	gotCalls := append([]callRecord(nil), calls...)
	mu.Unlock()
	if len(gotCalls) != 3 {
		t.Fatalf("host calls = %d, want 3: %+v", len(gotCalls), gotCalls)
	}
	want := []struct {
		hook, method string
		param, value string
	}{
		{RequestSettledSignalName, "read", "request", "req-7"},
		{SubmissionSettledSignalName, "read", "key", "key-9"},
		{WorkerWakeHookName, "current", "", ""},
	}
	for i, w := range want {
		got := gotCalls[i]
		if got.hook != w.hook || got.method != w.method {
			t.Errorf("call %d = %s.%s, want %s.%s", i, got.hook, got.method, w.hook, w.method)
		}
		if got.args == nil || len(got.args.Keys()) != 0 {
			t.Errorf("call %d args = %v, want empty (params carry contract params)", i, got.args)
		}
		if w.param == "" {
			if got.params != nil && len(got.params.Keys()) != 0 {
				t.Errorf("call %d params = %v, want empty", i, got.params)
			}
		} else if got.params == nil || got.params.Value(w.param) != w.value {
			t.Errorf("call %d params[%s] = %v, want %q", i, w.param, got.params, w.value)
		}
	}
	cancel()
	ref.Release()
	select {
	case <-runErr:
	case <-time.After(time.Second):
	}
}

func slotsOf(entry *delta.JsonObject) string {
	raw, _ := entry.Value("slots").([]any)
	names := make([]string, 0, len(raw))
	for _, item := range raw {
		if s, ok := item.(string); ok {
			names = append(names, s)
		}
	}
	return "[" + strings.Join(names, " ") + "]"
}

func TestWorkerHooksSDKHelpersEncodeDecodeAndBusy(t *testing.T) {
	raw, err := sdkWorkerEncode(SessionDeliveryResult{Kind: "delivered", Entry: "e1", Ancestors: []string{"a"}})
	if err != nil {
		t.Fatal(err)
	}
	rawJSON, err := sdkWorkerMarshalPlain(raw)
	if err != nil {
		t.Fatal(err)
	}
	var decoded SessionDeliveryResult
	if err := json.Unmarshal(rawJSON, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Kind != "delivered" || decoded.Entry != "e1" || len(decoded.Ancestors) != 1 {
		t.Fatalf("decoded = %+v", decoded)
	}
	if err := (SessionDeliveryResult{Kind: "bogus"}).Validate(); err == nil {
		t.Fatal("invalid delivery kind accepted")
	}
	for _, tc := range []struct {
		in   any
		want int
		ok   bool
	}{
		{WorkerBusyCount(3), 3, true},
		{int(2), 2, true},
		{float64(4), 4, true},
		{float64(1.5), 0, false},
		{float64(-1), 0, false},
		{"3", 0, false},
	} {
		got, ok := sdkWorkerBusyCount(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("sdkWorkerBusyCount(%v) = (%d, %v), want (%d, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}
