// SPDX-License-Identifier: MIT

package sdk

import (
	"bytes"
	"context"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/internal/jsonopts"
)

// Upstream registry and hook names (apps/roam/src/config/config-file.ts,
// apps/roam/src/things/contract.server.ts).
const (
	ConfigFilesRegistryName      = "pi.config-files"
	KeptDeclarationsRegistryName = "pi.things.kept-declarations"
	LockedKeepsRegistryName      = "pi.things.locked-keeps"
	PolicySnapshotsRegistryName  = "pi.things.policy"
	ConfigReaderContractName     = "pi.config.reader"
)

// ConfigFiles is the Chord registry token ("pi.config-files", v1): each plugin's
// config file declarations, contributed by server facets.
var ConfigFiles = mustDefineSDKRegistry(ConfigFilesRegistryName, 1)

// KeptDeclarations is the Chord registry token ("pi.things.kept-declarations", v1):
// the things keepers keep from config files, resolved by the Go policy compiler.
var KeptDeclarations = mustDefineSDKRegistry(KeptDeclarationsRegistryName, 1)

// LockedKeeps is the Chord registry token ("pi.things.locked-keeps", v1): things a
// locked switch keeps while it is locked on.
var LockedKeeps = mustDefineSDKRegistry(LockedKeepsRegistryName, 1)

// PolicySnapshots is the Chord registry token ("pi.things.policy", v1): the installed
// policy snapshot, served read-only by the Go host.
var PolicySnapshots = mustDefineSDKRegistry(PolicySnapshotsRegistryName, 1)

var _ registries.Registry[any, any] = ConfigFiles

// ConfigFileDeclaration is one plugin's config file declaration (upstream
// ConfigFileOptions erased: its JSON metadata).
type ConfigFileDeclaration struct {
	Name        string   `json:"name"`
	Format      string   `json:"format"`
	Schema      any      `json:"schema"`
	AdminSchema any      `json:"adminSchema"`
	Display     any      `json:"display"`
	Reporters   []string `json:"reporters"`
}

// JSON encodes the declaration for the pi.hooks.plugin bridge.
func (d ConfigFileDeclaration) JSON() *delta.JsonObject {
	if d.Format == "" {
		d.Format = "json"
	}
	reporters := make([]any, len(d.Reporters))
	for i, r := range d.Reporters {
		reporters[i] = r
	}
	return delta.JsonObjectOf(
		"name", d.Name,
		"format", d.Format,
		"schema", d.Schema,
		"adminSchema", d.AdminSchema,
		"display", d.Display,
		"reporters", reporters,
	)
}

// KeptDeclaration is one thing a keeper keeps from a config file (upstream
// KeptDeclaration schema).
type KeptDeclaration struct {
	Keeper     string `json:"keeper"`
	Kind       string `json:"kind"`
	Key        string `json:"key"`
	Layer      string `json:"layer"`
	Prepared   any    `json:"prepared"`
	File       string `json:"file"`
	Generation int64  `json:"generation"`
}

// JSON encodes the declaration for the pi.hooks.plugin bridge.
func (d KeptDeclaration) JSON() *delta.JsonObject {
	return delta.JsonObjectOf(
		"keeper", d.Keeper,
		"kind", d.Kind,
		"key", d.Key,
		"layer", d.Layer,
		"prepared", d.Prepared,
		"file", d.File,
		"generation", float64(d.Generation),
	)
}

// LockedKeepLock names the switch (a kind's locked field) that keeps a thing.
type LockedKeepLock struct {
	Kind  string `json:"kind"`
	Field string `json:"field"`
}

// LockedKeep is one thing a locked switch keeps (upstream LockedKeeps value).
type LockedKeep struct {
	Kind string         `json:"kind"`
	Key  string         `json:"key"`
	Lock LockedKeepLock `json:"lock"`
}

// JSON encodes the locked keep for the pi.hooks.plugin bridge.
func (k LockedKeep) JSON() *delta.JsonObject {
	return delta.JsonObjectOf(
		"kind", k.Kind,
		"key", k.Key,
		"lock", delta.JsonObjectOf("kind", k.Lock.Kind, "field", k.Lock.Field),
	)
}

// LockedField is a locked field: bound to a value, or frozen.
type LockedField struct {
	Kind  string
	Value any
}

// LockEntry is a gate or lock in force for one kind.
type LockEntry struct {
	Kind   string
	Since  int64
	Why    string
	By     string
	Seed   string
	Fields map[string]LockedField
}

// PolicyNow is the policy snapshot decoded from the Go host (upstream PolicyNow).
type PolicyNow struct {
	registered *delta.JsonObject
	Generation int64
	Restricts  bool
	Gates      map[string]LockEntry
	Locked     map[string]LockEntry
	Keeps      map[string]LockedKeepLock
	Raw        delta.JsonValue
}

// DecodePolicySnapshot decodes pi.things.policy's JSON snapshot. A nil/absent
// snapshot returns nil (callers must treat it as unavailable, fail-closed).
func DecodePolicySnapshot(raw delta.JsonValue) *PolicyNow {
	obj, ok := raw.(*delta.JsonObject)
	if !ok || obj == nil {
		return nil
	}
	now := &PolicyNow{
		Gates:  map[string]LockEntry{},
		Locked: map[string]LockEntry{},
		Keeps:  map[string]LockedKeepLock{},
		Raw:    raw,
	}
	g, ok := obj.Value("generation").(float64)
	if !ok || g <= 0 || g != float64(int64(g)) {
		return nil
	}
	now.Generation = int64(g)
	now.Restricts, _ = obj.Value("restricts").(bool)
	compiled, _ := obj.Value("compiled").(*delta.JsonObject)
	if compiled == nil {
		return nil
	}
	now.registered, _ = compiled.Value("kinds").(*delta.JsonObject)
	if now.registered == nil {
		return nil
	}
	decodeEntries := func(key string) map[string]LockEntry {
		out := map[string]LockEntry{}
		list, ok := obj.Value(key).([]any)
		if !ok {
			return nil
		}
		for _, item := range list {
			io, ok := item.(*delta.JsonObject)
			if !ok || io == nil {
				return nil
			}
			name, _ := io.Value("kind").(string)
			entryObj, _ := io.Value("entry").(*delta.JsonObject)
			if _, exists := out[name]; exists || name == "" || entryObj == nil {
				return nil
			}
			entry := LockEntry{Fields: map[string]LockedField{}}
			entry.Kind, _ = entryObj.Value("kind").(string)
			entry.Why, _ = entryObj.Value("why").(string)
			entry.By, _ = entryObj.Value("by").(string)
			entry.Seed, _ = entryObj.Value("seed").(string)
			if since, ok := entryObj.Value("since").(float64); ok {
				entry.Since = int64(since)
			}
			if entry.By != "pi" && entry.By != "admin" && entry.By != "organization" {
				return nil
			}
			if key == "gates" && entry.Kind != "applying" && entry.Kind != "heldClosed" {
				return nil
			}
			if key == "locked" && (entry.Kind != "locked" || entry.Seed == "") {
				return nil
			}
			if fields, ok := entryObj.Value("fields").(*delta.JsonObject); ok && fields != nil {
				for _, field := range fields.Keys() {
					fo, ok := fields.Value(field).(*delta.JsonObject)
					if !ok || fo == nil || field == "" {
						return nil
					}
					fk, _ := fo.Value("kind").(string)
					if fk != "value" && fk != "frozen" {
						return nil
					}
					entry.Fields[field] = LockedField{Kind: fk, Value: JSONValueToAny(fo.Value("value"))}
				}
			} else {
				return nil
			}
			out[name] = entry
		}
		return out
	}
	now.Gates = decodeEntries("gates")
	now.Locked = decodeEntries("locked")
	if now.Gates == nil || now.Locked == nil {
		return nil
	}
	if keeps, ok := obj.Value("keeps").(*delta.JsonObject); ok && keeps != nil {
		for _, thing := range keeps.Keys() {
			ko, ok := keeps.Value(thing).(*delta.JsonObject)
			if !ok || ko == nil {
				return nil
			}
			k, _ := ko.Value("kind").(string)
			f, _ := ko.Value("field").(string)
			if thing == "" || k == "" || f == "" {
				return nil
			}
			now.Keeps[thing] = LockedKeepLock{Kind: k, Field: f}
		}
	} else {
		return nil
	}
	return now
}

// JSONValueToAny converts a delta.JsonValue to plain Go JSON values.
func JSONValueToAny(v delta.JsonValue) any {
	switch x := v.(type) {
	case *delta.JsonObject:
		if x == nil {
			return nil
		}
		out := make(map[string]any, len(x.Keys()))
		for _, k := range x.Keys() {
			out[k] = JSONValueToAny(x.Value(k))
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = JSONValueToAny(item)
		}
		return out
	default:
		return v
	}
}

func marshalJSON(v any) ([]byte, error) {
	return jsonv2.Marshal(v, jsonopts.Stringify)
}

// LockChange is one field change a commit checks.
type LockChange struct {
	Field string
	From  any
	To    any
}

// CheckLocks refuses locked-field changes (upstream checkLocks). A nil snapshot
// is unavailable, never an allow.
func (p *PolicyNow) CheckLocks(kind, thing string, changes []LockChange) error {
	if p == nil || p.Generation <= 0 || p.Gates == nil || p.Locked == nil || p.registered == nil || !p.registered.Has(kind) {
		return errors.New("things: policy snapshot unavailable")
	}
	entry, ok := p.Gates[kind]
	if !ok {
		entry, ok = p.Locked[kind]
	}
	if ok && entry.Seed == "" {
		return errors.New("things: lock seed unavailable")
	}
	if !ok || thing != entry.Seed {
		return nil
	}
	same := func(a, b any) bool {
		ja, ea := marshalJSON(a)
		jb, eb := marshalJSON(b)
		return ea == nil && eb == nil && bytes.Equal(ja, jb)
	}
	for _, change := range changes {
		locked, ok := entry.Fields[change.Field]
		if !ok || same(change.From, change.To) {
			continue
		}
		if locked.Kind == "value" && same(change.To, locked.Value) {
			continue
		}
		return fmt.Errorf("things: %s's %s is locked by %s", kind, change.Field, entry.By)
	}
	return nil
}

// Protects reports the locked keep protecting thing from removal, if any.
func (p *PolicyNow) Protects(thing string) (LockedKeepLock, bool) {
	if p == nil {
		return LockedKeepLock{}, false
	}
	lock, ok := p.Keeps[thing]
	if !ok {
		return LockedKeepLock{}, false
	}
	entry, ok := p.Gates[lock.Kind]
	if !ok {
		entry, ok = p.Locked[lock.Kind]
	}
	if !ok {
		return LockedKeepLock{}, false
	}
	field, ok := entry.Fields[lock.Field]
	if !ok {
		return LockedKeepLock{}, false
	}
	if field.Kind == "frozen" {
		return lock, true
	}
	if v, ok := field.Value.(bool); ok && v {
		return lock, true
	}
	return LockedKeepLock{}, false
}

// --- HostBridgeClient extensions for config/policy ---

// PolicySnapshot fetches the host's installed policy snapshot live.
func (c *HostBridgeClient) PolicySnapshot(ctx context.Context) (*PolicyNow, error) {
	v, err := c.Call(ctx, PolicySnapshotsRegistryName, "snapshot", nil)
	if err != nil {
		return nil, err
	}
	now := DecodePolicySnapshot(v)
	if now == nil {
		return nil, errors.New("things: policy snapshot unavailable")
	}
	return now, nil
}

// ConfigState fetches one declared config file's current state live.
func (c *HostBridgeClient) ConfigState(ctx context.Context, name string) (*delta.JsonObject, error) {
	v, err := c.call(ctx, ConfigReaderContractName, "state", delta.JsonObjectOf("name", name), nil)
	if err != nil {
		return nil, err
	}
	obj, _ := v.(*delta.JsonObject)
	if obj == nil {
		return nil, nil
	}
	return obj, nil
}

// ConfigReconcile asks the host to re-read every declared config file.
func (c *HostBridgeClient) ConfigReconcile(ctx context.Context) error {
	_, err := c.Call(ctx, ConfigReaderContractName, "reconcile", nil)
	return err
}

// ConfigCurrent reports whether generation is the named file's newest.
func (c *HostBridgeClient) ConfigCurrent(ctx context.Context, name string, generation int64) (bool, error) {
	v, err := c.call(ctx, ConfigReaderContractName, "current", delta.JsonObjectOf("name", name), delta.JsonObjectOf("generation", float64(generation)))
	if err != nil {
		return false, err
	}
	ok, _ := v.(bool)
	return ok, nil
}

// ConfigReport sends an owner report for the current generation of name.
func (c *HostBridgeClient) ConfigReport(ctx context.Context, name string, report *delta.JsonObject) (bool, error) {
	if report == nil {
		return false, errors.New("chord/sdk: config report is required")
	}
	v, err := c.call(ctx, ConfigReaderContractName, "report", delta.JsonObjectOf("name", name), delta.JsonObjectOf("report", report))
	if err != nil {
		return false, err
	}
	ok, _ := v.(bool)
	return ok, nil
}
