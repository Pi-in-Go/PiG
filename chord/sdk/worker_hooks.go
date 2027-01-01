// SPDX-License-Identifier: MIT

package sdk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"sync"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/link"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
)

// Batch E worker lifecycle hook names (exact upstream @earendil-works/pi-roam/v1/server,
// /v1/worker and Durable signal names & versions).
const (
	WorkerRunnersRegistryName     = "pi.worker-runners"
	WorkerRunnerWrapsRegistryName = "pi.worker-runner-wraps"
	SessionDeliveriesRegistryName = "pi.things.session-deliveries"
	WorkerBusyRegistryName        = "pi.worker-busy"
	RequestSettledSignalName      = "pi.things.request-settled"
	SubmissionSettledSignalName   = "pi.submission-settled"
	WorkerWakeHookName            = "pi.worker.wake"

	// WorkerRunnerInnerHookName is the host-served local contract a
	// WorkerRunnerWrap calls to invoke its inner runner (params: token, method;
	// args: the inner method's args). Tokens are one-invocation and bound to the
	// wrap plugin that received them.
	WorkerRunnerInnerHookName = "pi.worker.runner-inner"
)

// SDK registry tokens for the Batch E hooks. Server-side tokens are
// contributed by server plugins; WorkerBusy is contributed by session worker
// plugins. They are streamed through the one existing pi.hooks.plugin bridge.
var (
	WorkerRunners     = mustDefineSDKRegistry(WorkerRunnersRegistryName, 1)
	WorkerRunnerWraps = mustDefineSDKRegistry(WorkerRunnerWrapsRegistryName, 1)
	SessionDeliveries = mustDefineSDKRegistry(SessionDeliveriesRegistryName, 1)
	WorkerBusy        = mustDefineSDKRegistry(WorkerBusyRegistryName, 1)
)

// WorkerBusyCount is a fixed WorkerBusy contribution (keep-alive count while nonzero).
type WorkerBusyCount int

// WorkerBusyCounter is a WorkerBusy contribution computed when the host
// composes the registry.
type WorkerBusyCounter interface {
	BusyCount() int
}

// WorkerState describes a session worker as its runner sees it.
type WorkerState struct {
	Status  string `json:"status"`
	PID     int    `json:"pid,omitempty"`
	Waiting string `json:"waiting,omitempty"`
	Reason  string `json:"reason,omitempty"`
}

// WorkerAppliedHost is one host's outcome in a worker reload.
type WorkerAppliedHost struct {
	Kind   string           `json:"kind"`
	Host   string           `json:"host"`
	Failed []map[string]any `json:"failed,omitzero"`
	Lines  []string         `json:"lines,omitzero"`
}

// WorkerReloadResult is what WorkerRunner.Reload returns.
type WorkerReloadResult struct {
	Hosts []WorkerAppliedHost `json:"hosts"`
}

// StartedWorker is what WorkerRunner.Start returns. Data carries the started
// worker's JSON result when the runner crosses the generic plugin bridge; nil
// for a local runner holding a Link.
type StartedWorker struct {
	Link    link.Link
	Refused func()
	Data    delta.JsonValue
}

// WorkerRunner manages session worker processes (upstream /v1/server WorkerRunner).
// Over the generic JSON bridge stop, retry, remove, stored, state, pids and
// reload cross as live slots; Start's Chord link is host-local.
type WorkerRunner interface {
	Start(ctx context.Context, address contracts.Address) (StartedWorker, error)
	Stop(ctx context.Context, session string) error
	Retry(session string)
	Remove(ctx context.Context, session string) error
	Stored(ctx context.Context) ([]string, error)
	State() map[string]WorkerState
	PIDs() []int
	Reload(ctx context.Context) (WorkerReloadResult, error)
}

// WorkerRunnerWrap wraps a WorkerRunner (upstream /v1/server WorkerRunnerWrap).
// The wrap receives the inner runner and invokes it inside its method
// implementations; contributions are composed inner-to-outer in plugin order.
type WorkerRunnerWrap func(inner WorkerRunner) WorkerRunner

// SessionDeliveryResult is what SessionDelivery.Deliver returns
// ({kind:"delivered", entry, ancestors?} or {kind:"gone"}).
type SessionDeliveryResult struct {
	Kind         string   `json:"kind"`
	Entry        string   `json:"entry,omitempty"`
	Ancestors    []string `json:"ancestors,omitzero"`
	Conversation string   `json:"conversation,omitempty"`
}

// SessionDelivery sends request deliveries to the worker owning the asking
// conversation (upstream /v1/server SessionDeliveries).
type SessionDelivery interface {
	Deliver(ctx context.Context, session string, delivery any) (SessionDeliveryResult, error)
	Main(ctx context.Context, session string) (SessionDeliveryResult, error)
}

// RequestSettledValue is the value delivered under RequestSettled.
type RequestSettledValue struct {
	Status string `json:"status"`
	Result any    `json:"result,omitempty"`
}

// WakeValue is the worker's current wake state (Durable Wake).
type WakeValue struct {
	Active bool     `json:"active"`
	At     *float64 `json:"at,omitempty"`
}

type workerSDKSlot = func(context.Context, delta.JsonValue) (delta.JsonValue, error)

func sdkWorkerPlain(v delta.JsonValue) any {
	switch x := v.(type) {
	case *delta.JsonObject:
		if x == nil {
			return nil
		}
		out := make(map[string]any, len(x.Keys()))
		for _, k := range x.Keys() {
			out[k] = sdkWorkerPlain(x.Value(k))
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = sdkWorkerPlain(item)
		}
		return out
	default:
		return v
	}
}

func sdkWorkerEncode(v any) (delta.JsonValue, error) {
	if v == nil {
		return nil, nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	decoded, err := delta.DecodeJson(raw) //perf:ok cold worker lifecycle bridge encoding Go struct to delta.JsonValue
	if err != nil {
		return nil, err
	}
	return decoded, nil
}

func sdkWorkerMarshalPlain(raw delta.JsonValue) ([]byte, error) {
	return json.Marshal(sdkWorkerPlain(raw))
}

func sdkWorkerObjectArg(raw delta.JsonValue) (*delta.JsonObject, error) {
	if raw == nil {
		return delta.JsonObjectOf(), nil
	}
	obj, ok := raw.(*delta.JsonObject)
	if !ok || obj == nil {
		return nil, errors.New("worker hooks: expected an object argument")
	}
	return obj, nil
}

func sdkWorkerArgString(raw delta.JsonValue, name string) (string, error) {
	obj, err := sdkWorkerObjectArg(raw)
	if err != nil {
		return "", err
	}
	value, _ := obj.Value(name).(string)
	if value == "" {
		return "", fmt.Errorf("worker hooks: %s is required", name)
	}
	return value, nil
}

func sdkWorkerDecodeAddress(args *delta.JsonObject) (contracts.Address, error) {
	kind, _ := args.Value("kind").(string)
	if kind == "" {
		return contracts.Address{}, errors.New("worker hooks: start address kind is required")
	}
	key, _ := args.Value("key").(string)
	params, _ := args.Value("params").(*delta.JsonObject)
	return contracts.Address{Kind: kind, Key: key, Params: params}, nil
}

func sdkWorkerRunnerCall(ctx context.Context, r WorkerRunner, method string, args *delta.JsonObject) (delta.JsonValue, error) {
	if ctx == nil {
		ctx = context.Background() //portlint:allow ctxmapping nil-context fallback for direct callers without a host context
	}
	if args == nil {
		args = delta.JsonObjectOf()
	}
	session := func() (string, error) {
		value, _ := args.Value("session").(string)
		if value == "" {
			return "", errors.New("worker hooks: session is required")
		}
		return value, nil
	}
	switch method {
	case "start":
		address, err := sdkWorkerDecodeAddress(args)
		if err != nil {
			return nil, err
		}
		started, err := r.Start(ctx, address)
		if err != nil {
			return nil, err
		}
		if started.Data != nil {
			return started.Data, nil
		}
		return delta.JsonObjectOf("refused", started.Refused != nil), nil
	case "stop":
		id, err := session()
		if err != nil {
			return nil, err
		}
		return nil, r.Stop(ctx, id)
	case "retry":
		id, err := session()
		if err != nil {
			return nil, err
		}
		r.Retry(id)
		return nil, nil
	case "remove":
		id, err := session()
		if err != nil {
			return nil, err
		}
		return nil, r.Remove(ctx, id)
	case "stored":
		list, err := r.Stored(ctx)
		if err != nil {
			return nil, err
		}
		return sdkWorkerEncode(list)
	case "state":
		return sdkWorkerEncode(r.State())
	case "pids":
		return sdkWorkerEncode(r.PIDs())
	case "reload":
		res, err := r.Reload(ctx)
		if err != nil {
			return nil, err
		}
		return sdkWorkerEncode(res)
	default:
		return nil, fmt.Errorf("worker hooks: runner method %q is not bridged", method)
	}
}

func sdkWorkerRunnerSlots(r WorkerRunner) map[string]workerSDKSlot {
	methods := []string{"start", "stop", "retry", "remove", "stored", "state", "pids", "reload"}
	slots := make(map[string]workerSDKSlot, len(methods))
	for _, method := range methods {
		m := method
		slots[m] = func(ctx context.Context, raw delta.JsonValue) (delta.JsonValue, error) {
			args, err := sdkWorkerObjectArg(raw)
			if err != nil {
				return nil, err
			}
			return sdkWorkerRunnerCall(ctx, r, m, args)
		}
	}
	return slots
}

func sdkWorkerRunnerWrap(v any) (WorkerRunnerWrap, bool) {
	switch wrap := v.(type) {
	case WorkerRunnerWrap:
		if wrap == nil {
			return nil, false
		}
		return wrap, true
	case func(WorkerRunner) WorkerRunner:
		if wrap == nil {
			return nil, false
		}
		return WorkerRunnerWrap(wrap), true
	default:
		return nil, false
	}
}

// sdkInnerWorkerRunner is the inner runner handed to a Go wrap; every method
// calls back to the host's pi.worker.runner-inner continuation with the token
// the host gave this wrap invocation.
type sdkInnerWorkerRunner struct {
	ctx   context.Context
	token string
}

func (r *sdkInnerWorkerRunner) call(ctx context.Context, method string, args *delta.JsonObject) (delta.JsonValue, error) {
	if ctx == nil {
		ctx = r.ctx
	}
	hostCtx, ok := ctx.(host.Ctx)
	if !ok {
		return nil, errors.New("chord/sdk: worker runner inner requires a host context")
	}
	if args == nil {
		args = delta.JsonObjectOf()
	}
	contract, err := HooksHostBridgeContract(nil)
	if err != nil {
		return nil, err
	}
	ref, err := hostCtx.Get(contract, delta.JsonObjectOf(), host.GetOptions{})
	if err != nil {
		return nil, err
	}
	defer ref.Release()
	return ref.Call("call", delta.JsonObjectOf(
		"hook", WorkerRunnerInnerHookName,
		"params", delta.JsonObjectOf("token", r.token, "method", method),
		"method", "call",
		"args", args,
	), ctx)
}

func (r *sdkInnerWorkerRunner) Start(ctx context.Context, address contracts.Address) (StartedWorker, error) {
	raw, err := r.call(ctx, "start", delta.JsonObjectOf(
		"kind", address.Kind,
		"key", address.Key,
		"params", address.Params,
	))
	if err != nil {
		return StartedWorker{}, err
	}
	return StartedWorker{Data: raw}, nil
}

func (r *sdkInnerWorkerRunner) Stop(ctx context.Context, session string) error {
	_, err := r.call(ctx, "stop", delta.JsonObjectOf("session", session))
	return err
}

func (r *sdkInnerWorkerRunner) Retry(session string) {
	_, _ = r.call(r.ctx, "retry", delta.JsonObjectOf("session", session))
}

func (r *sdkInnerWorkerRunner) Remove(ctx context.Context, session string) error {
	_, err := r.call(ctx, "remove", delta.JsonObjectOf("session", session))
	return err
}

func (r *sdkInnerWorkerRunner) Stored(ctx context.Context) ([]string, error) {
	raw, err := r.call(ctx, "stored", delta.JsonObjectOf())
	if err != nil {
		return nil, err
	}
	rawJSON, err := sdkWorkerMarshalPlain(raw)
	if err != nil {
		return nil, err
	}
	var out []string
	if err := json.Unmarshal(rawJSON, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *sdkInnerWorkerRunner) State() map[string]WorkerState {
	raw, err := r.call(r.ctx, "state", delta.JsonObjectOf())
	if err != nil {
		return nil
	}
	rawJSON, err := sdkWorkerMarshalPlain(raw)
	if err != nil {
		return nil
	}
	var out map[string]WorkerState
	if err := json.Unmarshal(rawJSON, &out); err != nil {
		return nil
	}
	return out
}

func (r *sdkInnerWorkerRunner) PIDs() []int {
	raw, err := r.call(r.ctx, "pids", delta.JsonObjectOf())
	if err != nil {
		return nil
	}
	rawJSON, err := sdkWorkerMarshalPlain(raw)
	if err != nil {
		return nil
	}
	var out []int
	if err := json.Unmarshal(rawJSON, &out); err != nil {
		return nil
	}
	return out
}

func (r *sdkInnerWorkerRunner) Reload(ctx context.Context) (WorkerReloadResult, error) {
	raw, err := r.call(ctx, "reload", delta.JsonObjectOf())
	if err != nil {
		return WorkerReloadResult{}, err
	}
	rawJSON, err := sdkWorkerMarshalPlain(raw)
	if err != nil {
		return WorkerReloadResult{}, err
	}
	var out WorkerReloadResult
	if err := json.Unmarshal(rawJSON, &out); err != nil {
		return WorkerReloadResult{}, err
	}
	return out, nil
}

func sdkWorkerRunnerWrapSlot(wrap WorkerRunnerWrap) workerSDKSlot {
	return func(ctx context.Context, raw delta.JsonValue) (delta.JsonValue, error) {
		obj, err := sdkWorkerObjectArg(raw)
		if err != nil {
			return nil, err
		}
		token, _ := obj.Value("inner").(string)
		method, _ := obj.Value("method").(string)
		if token == "" || method == "" {
			return nil, errors.New("worker hooks: wrap run requires inner token and method")
		}
		args, err := sdkWorkerObjectArg(obj.Value("args"))
		if err != nil {
			return nil, err
		}
		inner := &sdkInnerWorkerRunner{ctx: ctx, token: token}
		wrapped := wrap(inner)
		if wrapped == nil {
			return nil, errors.New("worker hooks: wrap returned nil runner")
		}
		return sdkWorkerRunnerCall(ctx, wrapped, method, args)
	}
}

func sdkWorkerBusyCount(v any) (int, bool) {
	var f float64
	switch n := v.(type) {
	case WorkerBusyCount:
		return int(n), true
	case WorkerBusyCounter:
		if n == nil {
			return 0, false
		}
		return n.BusyCount(), true
	case int:
		f = float64(n)
	case int8:
		f = float64(n)
	case int16:
		f = float64(n)
	case int32:
		f = float64(n)
	case int64:
		f = float64(n)
	case uint:
		f = float64(n)
	case uint8:
		f = float64(n)
	case uint16:
		f = float64(n)
	case uint32:
		f = float64(n)
	case uint64:
		f = float64(n)
	case float64:
		f = n
	case float32:
		f = float64(n)
	default:
		return 0, false
	}
	if math.IsNaN(f) || math.IsInf(f, 0) || float64(int(f)) != f || f < 0 || f > math.MaxInt32 {
		return 0, false
	}
	return int(f), true
}

func sdkWorkerDeliverySlots(d SessionDelivery) map[string]workerSDKSlot {
	slots := map[string]workerSDKSlot{}
	slots["deliver"] = func(ctx context.Context, raw delta.JsonValue) (delta.JsonValue, error) {
		obj, err := sdkWorkerObjectArg(raw)
		if err != nil {
			return nil, err
		}
		session, _ := obj.Value("session").(string)
		if session == "" {
			return nil, errors.New("worker hooks: deliver session is required")
		}
		res, err := d.Deliver(ctx, session, sdkWorkerPlain(obj.Value("delivery")))
		if err != nil {
			return nil, err
		}
		return sdkWorkerEncode(res)
	}
	slots["main"] = func(ctx context.Context, raw delta.JsonValue) (delta.JsonValue, error) {
		session, err := sdkWorkerArgString(raw, "session")
		if err != nil {
			return nil, err
		}
		res, err := d.Main(ctx, session)
		if err != nil {
			return nil, err
		}
		return sdkWorkerEncode(res)
	}
	return slots
}

type sdkWorkerHookSpec struct {
	name  string
	token registries.Registry[any, any]
}

var sdkWorkerHookSpecs = []sdkWorkerHookSpec{
	{WorkerRunnersRegistryName, WorkerRunners},
	{WorkerRunnerWrapsRegistryName, WorkerRunnerWraps},
	{SessionDeliveriesRegistryName, SessionDeliveries},
	{WorkerBusyRegistryName, WorkerBusy},
}

func sdkWorkerHookAddEntries(out *delta.JsonObject, vals []any) {
	for i, spec := range sdkWorkerHookSpecs {
		var entries []any
		if i < len(vals) {
			if arr, ok := vals[i].([]any); ok && arr != nil {
				entries = arr
			}
		}
		if entries == nil {
			entries = []any{}
		}
		out.Set(spec.name, entries)
	}
}

func sdkWorkerHookWatches(self host.Self) []any {
	out := make([]any, 0, len(sdkWorkerHookSpecs))
	for _, spec := range sdkWorkerHookSpecs {
		out = append(out, self.Registry(spec.token))
	}
	return out
}

// serveSDKWorkerHookRegistries serves the Batch E SDK registries locally in
// HooksBridgeFacet so their entries and live slots stream through the one
// existing pi.hooks.plugin bridge (no second transport contract).
func serveSDKWorkerHookRegistries(
	fh host.FacetHost,
	mu *sync.RWMutex,
	liveSlots map[string]map[string]map[string]func(context.Context, delta.JsonValue) (delta.JsonValue, error),
) error {
	compose := func(hook string, table registries.RegistryTable[any], ctx registries.ComposeContext,
		extract func(item registries.RegistryEntry[any]) (delta.JsonValue, map[string]workerSDKSlot, bool),
	) (any, error) {
		entries := make([]any, 0, len(table))
		slotMap := make(map[string]map[string]workerSDKSlot)
		for i, item := range table {
			contribID := fmt.Sprintf("%s#%d", item.Plugin, i+1)
			value, slots, ok := extract(item)
			if !ok {
				if ctx.Report != nil {
					ctx.Report(registries.RegistryConflict{
						Message: fmt.Sprintf("%s: invalid contribution from %q", hook, item.Plugin),
						Plugins: []string{item.Plugin},
					})
				}
				continue
			}
			names := make([]string, 0, len(slots))
			for name := range slots {
				names = append(names, name)
			}
			sort.Strings(names)
			slotNames := make([]any, len(names))
			for j, name := range names {
				slotNames[j] = name
			}
			slotMap[contribID] = slots
			entries = append(entries, delta.JsonObjectOf(
				"plugin", item.Plugin,
				"contribId", contribID,
				"value", value,
				"slots", slotNames,
			))
		}
		mu.Lock()
		liveSlots[hook] = slotMap
		mu.Unlock()
		return entries, nil
	}

	if err := fh.Serve(WorkerRunners, registries.RegistryProvider[any, any]{
		Compose: func(table registries.RegistryTable[any], ctx registries.ComposeContext) (any, error) {
			return compose(WorkerRunnersRegistryName, table, ctx, func(item registries.RegistryEntry[any]) (delta.JsonValue, map[string]workerSDKSlot, bool) {
				runner, ok := item.Value.(WorkerRunner)
				if !ok || runner == nil {
					return nil, nil, false
				}
				return delta.JsonObjectOf(), sdkWorkerRunnerSlots(runner), true
			})
		},
	}.Erase(), host.ServeOptions{}); err != nil {
		return err
	}

	if err := fh.Serve(WorkerRunnerWraps, registries.RegistryProvider[any, any]{
		Compose: func(table registries.RegistryTable[any], ctx registries.ComposeContext) (any, error) {
			return compose(WorkerRunnerWrapsRegistryName, table, ctx, func(item registries.RegistryEntry[any]) (delta.JsonValue, map[string]workerSDKSlot, bool) {
				wrap, ok := sdkWorkerRunnerWrap(item.Value)
				if !ok {
					return nil, nil, false
				}
				return delta.JsonObjectOf(), map[string]workerSDKSlot{
					"run": sdkWorkerRunnerWrapSlot(wrap),
				}, true
			})
		},
	}.Erase(), host.ServeOptions{}); err != nil {
		return err
	}

	if err := fh.Serve(SessionDeliveries, registries.RegistryProvider[any, any]{
		Compose: func(table registries.RegistryTable[any], ctx registries.ComposeContext) (any, error) {
			return compose(SessionDeliveriesRegistryName, table, ctx, func(item registries.RegistryEntry[any]) (delta.JsonValue, map[string]workerSDKSlot, bool) {
				delivery, ok := item.Value.(SessionDelivery)
				if !ok || delivery == nil {
					return nil, nil, false
				}
				return delta.JsonObjectOf(), sdkWorkerDeliverySlots(delivery), true
			})
		},
	}.Erase(), host.ServeOptions{}); err != nil {
		return err
	}

	return fh.Serve(WorkerBusy, registries.RegistryProvider[any, any]{
		Compose: func(table registries.RegistryTable[any], ctx registries.ComposeContext) (any, error) {
			return compose(WorkerBusyRegistryName, table, ctx, func(item registries.RegistryEntry[any]) (delta.JsonValue, map[string]workerSDKSlot, bool) {
				count, ok := sdkWorkerBusyCount(item.Value)
				if !ok {
					return nil, nil, false
				}
				return float64(count), map[string]workerSDKSlot{}, true
			})
		},
	}.Erase(), host.ServeOptions{})
}

func (c *HostBridgeClient) callWithParams(ctx context.Context, hook, method string, params, args *delta.JsonObject) (delta.JsonValue, error) {
	if c == nil || c.ref == nil {
		return nil, errors.New("chord/sdk: host bridge client is nil")
	}
	if params == nil {
		params = delta.JsonObjectOf()
	}
	if args == nil {
		args = delta.JsonObjectOf()
	}
	return c.ref.Call("call", delta.JsonObjectOf(
		"hook", hook,
		"params", params,
		"method", method,
		"args", args,
	), ctx)
}

// RequestSettled reads the live RequestSettled value for request from the
// worker host (nil while unsettled). The request is a contract parameter.
func (c *HostBridgeClient) RequestSettled(ctx context.Context, request string) (*RequestSettledValue, error) {
	raw, err := c.callWithParams(ctx, RequestSettledSignalName, "read", delta.JsonObjectOf("request", request), nil)
	if err != nil || raw == nil {
		return nil, err
	}
	rawJSON, err := sdkWorkerMarshalPlain(raw)
	if err != nil {
		return nil, err
	}
	var out RequestSettledValue
	if err := json.Unmarshal(rawJSON, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SubmissionSettled reads the settled submission record for key from the
// worker host (nil while unsettled). The key is a contract parameter.
func (c *HostBridgeClient) SubmissionSettled(ctx context.Context, key string) (map[string]any, error) {
	raw, err := c.callWithParams(ctx, SubmissionSettledSignalName, "read", delta.JsonObjectOf("key", key), nil)
	if err != nil || raw == nil {
		return nil, err
	}
	out, ok := sdkWorkerPlain(raw).(map[string]any)
	if !ok {
		return nil, errors.New("worker hooks: expected object for submission settled")
	}
	return out, nil
}

// WorkerWake reads the worker's live Durable wake state.
func (c *HostBridgeClient) WorkerWake(ctx context.Context) (*WakeValue, error) {
	raw, err := c.callWithParams(ctx, WorkerWakeHookName, "current", nil, nil)
	if err != nil || raw == nil {
		return nil, err
	}
	rawJSON, err := sdkWorkerMarshalPlain(raw)
	if err != nil {
		return nil, err
	}
	var out WakeValue
	if err := json.Unmarshal(rawJSON, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SessionDeliveryResult validates that a delivery result names a known kind.
func (r SessionDeliveryResult) Validate() error {
	switch r.Kind {
	case "delivered", "gone", "main":
		return nil
	default:
		return fmt.Errorf("worker hooks: invalid session delivery result kind %q", r.Kind)
	}
}
