package roamharness

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// KindRef identifies a thing or workspace kind and its Chord contract name for call-scoped lookups.
type KindRef struct {
	Name         base.KindName
	ContractName string
}

// CallCtx is a Chord call-scope context providing the caller's principal and contract Get
// (porting Ctx<P4Principal> in upstream worker calls).
type CallCtx interface {
	Principal() base.P4Principal
	Get(ctx context.Context, contract string, params map[string]any) (any, error)
}

// ChordScope runs a callback in a fresh Chord call scope on the worker host
// (porting `chord(fn, context)` in upstream worker tools).
type ChordScope interface {
	Run(ctx context.Context, fn func(ctx context.Context, call CallCtx) (any, error)) (any, error)
}

// ThingHandle is a live reference to an opened thing for a single call scope.
type ThingHandle interface {
	Granted() map[string]bool
	Call(ctx context.Context, method string, args any) (any, error)
	StateValue(name string) any
}

// AgentRef is a live reference to the session's agent thing.
type AgentRef interface {
	Granted() map[string]bool
	StateValue(name string) any
}

// WorkspaceInfo describes a Workspace's info state.
type WorkspaceInfo struct {
	Present   bool
	Workspace base.WorkspaceId
	Kind      base.KindName
	Name      string
	Parent    base.WorkspaceId
}

// WorkspaceRef is a live reference to a Workspace contract.
type WorkspaceRef interface {
	WatchedRef
	Info() WorkspaceInfo
	HasMakes() bool
	Makes() []base.KindName
	Granted() map[string]bool
	MakeThing(ctx context.Context, kind base.KindName, name string, input any) (base.ThingId, error)
	MakeWorkspace(ctx context.Context, kind base.KindName, name string, input any) (base.WorkspaceId, error)
	RemoveThing(ctx context.Context, thing base.ThingId) error
	RemoveWorkspace(ctx context.Context, workspace base.WorkspaceId) error
	SetName(ctx context.Context, name string) error
	RenameThing(ctx context.Context, thing base.ThingId, name string) error
}

// ThingsListRow is one row of ThingsList.list as the agents' tools inspect it.
type ThingListRow struct {
	Thing      base.ThingId
	Kind       base.KindName
	Implements base.KindName
	Name       string
	From       *base.WorkspaceId // nil when living in the queried workspace ("here")
	Hidden     bool
	LetIn      bool
	Ticks      []string
}

// ThingsListRef reads a ThingsList snapshot once for a call.
type ThingsListRef interface {
	ReadRows(ctx context.Context) ([]ThingListRow, error)
}

// Place identifies a workspace by id and name.
type Place struct {
	Workspace base.WorkspaceId `json:"workspace"`
	Name      string           `json:"name"`
}

// RolePlaceRow is one row of RolePlaces.list.
type RolePlaceRow struct {
	Workspace base.WorkspaceId
	Kind      base.KindName
	Name      string
	Role      string
	Path      []Place
}

// RolePlacesRef reads a RolePlaces snapshot once for a call.
type RolePlacesRef interface {
	ReadRows(ctx context.Context) ([]RolePlaceRow, error)
}

// LocatePathRow is one workspace step on a Locate path.
type LocatePathRow struct {
	Workspace base.WorkspaceId
	Kind      base.KindName
	Name      string
	Present   bool
}

// LocateRow describes the located target row.
type LocateRow struct {
	Name    string
	From    *base.WorkspaceId
	LetIn   bool
	Present bool
}

// LocateAnswer is the value of Locate.located.
type LocateAnswer struct {
	Kind      string // "ready" | "denied"
	Placement string // "here" | "above" | "hidden" | "workspace" | ...
	Path      []LocatePathRow
	Row       LocateRow
}

// LocateRef provides Locate.located.
type LocateRef interface {
	Located() LocateAnswer
}

// ThingPlaceRef provides ThingPlace.workspace.
type ThingPlaceRef interface {
	Workspace() base.WorkspaceId
}

// MakeRule describes who may make a kind and at what minimum agent rung.
type MakeRule struct {
	For           string // "anyone" | "people"
	AtLeastAgents string // "viewer" | "participant" | "editor" | "admin"
}

// KindViewInfo is one kind entry from ThingKindsView.
type KindViewInfo struct {
	Name        base.KindName
	Makers      things.Makers
	Make        *MakeRule // nil when only its plugin makes it
	Override    bool
	OnePerPlace bool
}

// WorkspaceKindViewInfo is one workspace kind entry from ThingKindsView.
type WorkspaceKindViewInfo struct {
	Name   base.KindName
	Makers things.Makers
	Make   *MakeRule // nil when only its plugin makes it
	Leaf   bool
}

// ThingKindsViewRef provides ThingKindsView snapshots.
type ThingKindsViewRef interface {
	Kinds() map[base.KindName]KindViewInfo
	WorkspaceKinds() map[base.KindName]WorkspaceKindViewInfo
	Interfaces() map[base.KindName]bool
}

// HostChordScope adapts a real Chord host.Host and contract map into a ChordScope.
type HostChordScope struct {
	Host      host.Host
	Principal data.Principal
	Contracts map[string]*contracts.Contract
}

// Run executes fn inside Host.Root with Principal.
func (s *HostChordScope) Run(ctx context.Context, fn func(ctx context.Context, call CallCtx) (any, error)) (any, error) {
	if s == nil || s.Host == nil {
		return nil, fmt.Errorf("roamharness: Chord host unavailable")
	}
	return s.Host.Root(func(hctx host.Ctx) (any, error) {
		return fn(hctx, &hostCallCtx{ctx: hctx, contracts: s.Contracts})
	}, ctx, host.RootOptions{Principal: s.Principal})
}

type hostCallCtx struct {
	ctx       host.Ctx
	contracts map[string]*contracts.Contract
}

func (c *hostCallCtx) Principal() base.P4Principal {
	p, _ := base.ParsePrincipal(c.ctx.Principal())
	return p
}

func (c *hostCallCtx) Get(ctx context.Context, contractName string, params map[string]any) (any, error) {
	typ := c.contracts[contractName]
	if typ == nil {
		return nil, fmt.Errorf("roamharness: unknown contract %q", contractName)
	}
	var jObj *delta.JsonObject
	if len(params) > 0 {
		pairs := make([]any, 0, len(params)*2)
		for k, v := range params {
			pairs = append(pairs, k, v)
		}
		jObj = delta.JsonObjectOf(pairs...)
	} else {
		jObj = delta.JsonObjectOf()
	}
	ref, err := c.ctx.Get(typ, jObj, host.GetOptions{})
	if err != nil {
		return nil, err
	}
	switch contractName {
	case WorkspaceKindName:
		return &hostWorkspaceRef{ref: ref}, nil
	case ContractKinds:
		return &hostKindsViewRef{ref: ref}, nil
	case ContractLocate:
		return &hostLocateRef{ref: ref}, nil
	case ContractThingsList:
		return &hostThingsListRef{ref: ref}, nil
	case ContractThingPlace:
		return &hostThingPlaceRef{ref: ref}, nil
	default:
		return &hostThingHandle{ref: ref}, nil
	}
}

type hostThingHandle struct {
	ref *host.Reference
}

func (h *hostThingHandle) Granted() map[string]bool {
	g, err := h.ref.Granted()
	if err != nil {
		return nil
	}
	return g
}

func (h *hostThingHandle) Call(ctx context.Context, method string, args any) (any, error) {
	return h.ref.Call(method, toDeltaJSON(args), ctx)
}

func (h *hostThingHandle) StateValue(name string) any {
	v, ok := memberJSONValue(h.ref, name)
	if !ok {
		return nil
	}
	return v
}

func memberJSONValue(ref *host.Reference, name string) (delta.JsonValue, bool) {
	if ref == nil {
		return nil, false
	}
	m := ref.Member(name)
	if m == nil {
		return nil, false
	}
	v, err := m.Value()
	if err != nil {
		return nil, false
	}
	return v, true
}

type hostWorkspaceRef struct {
	ref *host.Reference
}

func (w *hostWorkspaceRef) State() chord.NativeWatchable[*host.RefState] { return w.ref.State() }

func (w *hostWorkspaceRef) Info() WorkspaceInfo {
	v, ok := memberJSONValue(w.ref, "info")
	if !ok {
		return WorkspaceInfo{}
	}
	var info WorkspaceInfo
	if raw, err := json.Marshal(v); err == nil {
		_ = json.Unmarshal(raw, &info)
	}
	return info
}

func (w *hostWorkspaceRef) HasMakes() bool {
	return w.ref.Member("makes") != nil
}

func (w *hostWorkspaceRef) Makes() []base.KindName {
	v, ok := memberJSONValue(w.ref, "makes")
	if !ok {
		return nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var out []base.KindName
	_ = json.Unmarshal(raw, &out)
	return out
}

func (w *hostWorkspaceRef) Granted() map[string]bool {
	g, err := w.ref.Granted()
	if err != nil {
		return nil
	}
	return g
}

func (w *hostWorkspaceRef) MakeThing(ctx context.Context, kind base.KindName, name string, input any) (base.ThingId, error) {
	res, err := w.ref.Call("makeThing", delta.JsonObjectOf("kind", string(kind), "name", name, "input", toDeltaJSON(input)), ctx)
	if err != nil {
		return "", err
	}
	if obj, ok := res.(*delta.JsonObject); ok {
		if id, ok := obj.Value("thing").(string); ok {
			return base.ThingId(id), nil
		}
	}
	return "", fmt.Errorf("roamharness: makeThing returned unexpected result %T", res)
}

func (w *hostWorkspaceRef) MakeWorkspace(ctx context.Context, kind base.KindName, name string, input any) (base.WorkspaceId, error) {
	res, err := w.ref.Call("makeWorkspace", delta.JsonObjectOf("kind", string(kind), "name", name, "input", toDeltaJSON(input)), ctx)
	if err != nil {
		return "", err
	}
	if obj, ok := res.(*delta.JsonObject); ok {
		if id, ok := obj.Value("workspace").(string); ok {
			return base.WorkspaceId(id), nil
		}
	}
	return "", fmt.Errorf("roamharness: makeWorkspace returned unexpected result %T", res)
}

func (w *hostWorkspaceRef) RemoveThing(ctx context.Context, thing base.ThingId) error {
	_, err := w.ref.Call("removeThing", delta.JsonObjectOf("thing", string(thing)), ctx)
	return err
}

func (w *hostWorkspaceRef) RemoveWorkspace(ctx context.Context, workspace base.WorkspaceId) error {
	_, err := w.ref.Call("removeWorkspace", delta.JsonObjectOf("workspace", string(workspace)), ctx)
	return err
}

func (w *hostWorkspaceRef) SetName(ctx context.Context, name string) error {
	_, err := w.ref.Call("setName", delta.JsonObjectOf("name", name), ctx)
	return err
}

func (w *hostWorkspaceRef) RenameThing(ctx context.Context, thing base.ThingId, name string) error {
	_, err := w.ref.Call("renameThing", delta.JsonObjectOf("thing", string(thing), "name", name), ctx)
	return err
}

type hostKindsViewRef struct {
	ref *host.Reference
}

func (k *hostKindsViewRef) Kinds() map[base.KindName]KindViewInfo {
	out := make(map[base.KindName]KindViewInfo)
	v, ok := memberJSONValue(k.ref, "kinds")
	if !ok {
		return out
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return out
	}
	var decoded map[string]things.KindView
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return out
	}
	for name, kv := range decoded {
		out[base.KindName(name)] = KindViewInfo{
			Name:        base.KindName(kv.Name),
			Makers:      kv.Makers,
			Override:    kv.Stacking == things.StackingNearest,
			OnePerPlace: kv.Stacking == things.StackingNearest,
		}
	}
	return out
}

func (k *hostKindsViewRef) WorkspaceKinds() map[base.KindName]WorkspaceKindViewInfo {
	out := make(map[base.KindName]WorkspaceKindViewInfo)
	v, ok := memberJSONValue(k.ref, "workspaceKinds")
	if !ok {
		return out
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return out
	}
	var decoded map[string]things.WorkspaceKindView
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return out
	}
	for name, wkv := range decoded {
		out[base.KindName(name)] = WorkspaceKindViewInfo{
			Name:   base.KindName(wkv.Name),
			Makers: wkv.Makers,
			Leaf:   wkv.Leaf,
		}
	}
	return out
}

func (k *hostKindsViewRef) Interfaces() map[base.KindName]bool {
	out := make(map[base.KindName]bool)
	v, ok := memberJSONValue(k.ref, "interfaces")
	if !ok {
		return out
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return out
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return out
	}
	for name := range decoded {
		out[base.KindName(name)] = true
	}
	return out
}

type hostLocateRef struct {
	ref *host.Reference
}

func (l *hostLocateRef) Located() LocateAnswer {
	v, ok := memberJSONValue(l.ref, "located")
	if !ok {
		return LocateAnswer{Kind: "denied"}
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return LocateAnswer{Kind: "denied"}
	}
	var ans things.LocateAnswer
	if err := json.Unmarshal(raw, &ans); err != nil {
		return LocateAnswer{Kind: "denied"}
	}
	out := LocateAnswer{
		Kind:      ans.Kind,
		Placement: ans.Placement,
		Path:      make([]LocatePathRow, len(ans.Path)),
	}
	for i, step := range ans.Path {
		out.Path[i] = LocatePathRow{
			Workspace: base.WorkspaceId(step.Workspace),
			Kind:      base.KindName(step.Kind),
			Name:      step.Name,
			Present:   step.Present,
		}
	}
	if ans.ThingRow != nil {
		var from *base.WorkspaceId
		if !ans.ThingRow.Here && len(ans.Path) > 0 {
			// When from is not explicit, ThingRow.Here=false indicates above.
			ws := base.WorkspaceId(ans.Path[0].Workspace)
			from = &ws
		}
		out.Row = LocateRow{
			Name:  ans.ThingRow.Name,
			From:  from,
			LetIn: ans.ThingRow.LetIn,
		}
	} else if ans.PathRow != nil {
		out.Row = LocateRow{
			Name:    ans.PathRow.Name,
			Present: ans.PathRow.Present,
		}
	}
	return out
}

type hostThingsListRef struct {
	ref *host.Reference
}

func (t *hostThingsListRef) ReadRows(_ context.Context) ([]ThingListRow, error) {
	v, ok := memberJSONValue(t.ref, "list")
	if !ok {
		return nil, nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var rows []things.ThingListRow
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, err
	}
	out := make([]ThingListRow, len(rows))
	for i, r := range rows {
		out[i] = ThingListRow{
			Thing:      base.ThingId(r.Thing),
			Kind:       base.KindName(r.Kind),
			Implements: base.KindName(r.Implements),
			Name:       r.Name,
			Hidden:     r.Hidden,
			LetIn:      true,
			Ticks:      r.Ticks,
		}
	}
	return out, nil
}

type hostThingPlaceRef struct {
	ref *host.Reference
}

func (p *hostThingPlaceRef) Workspace() base.WorkspaceId {
	v, ok := memberJSONValue(p.ref, "workspace")
	if !ok {
		return ""
	}
	s, _ := v.(string)
	return base.WorkspaceId(s)
}

func toDeltaJSON(v any) delta.JsonValue {
	if v == nil {
		return nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	jv, err := delta.DecodeJson(b)
	if err != nil {
		return nil
	}
	return jv
}
