package preferences

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/documents"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/store"
)

// ValuesTable is the Chord SQLite table `p4.preferences.values` v1
// (key: [person, key]; columns: person, key, version, value JSON).
// Upstream: apps/p4/plugins/preferences/store.ts:38-42.
var ValuesTable = mustDefineTable(PluginID("values"), store.TableOptions{
	Version: 1,
	Columns: []store.ColumnProp{
		store.Col("person", store.Str()),
		store.Col("key", store.Str()),
		store.Col("version", store.Int()),
		store.Col("value", store.Json(contracts.Unknown(), store.JsonColumnOptions{Version: 1})),
	},
	Key: []string{"person", "key"},
})

func mustDefineTable(name string, opts store.TableOptions) *store.TableDefinition {
	def, err := store.DefineTable(name, opts)
	if err != nil {
		panic(fmt.Sprintf("preferences: define table %s: %v", name, err))
	}
	return def
}

// ServeStore serves PreferenceStore (`p4.preferences.store`) on h.
// Validation and writes run inside the same transaction.
// Upstream: apps/p4/plugins/preferences/store.ts:45-86.
func ServeStore(h host.FacetHost) error {
	return h.Serve(
		PreferenceStore,
		host.LocalFactory(func(_ *delta.JsonObject, plain host.Self) (contracts.MembersImplementation, error) {
			self := plain.(host.StoreSelf)
			values := self.Table(ValuesTable)
			declarations := self.Registry(base.EraseRegistry(Preferences))

			valuesQueries := self.Queries(
				values,
				host.QueriesOptions{
					Reads: []string{"version", "value"},
					Map: func(r store.Row, _ host.PartnerRow) (delta.JsonValue, error) {
						return delta.JsonObjectOf(
							"version", jsonInt(r["version"]),
							"value", r["value"],
						), nil
					},
				},
				map[string]host.QueryBuilder{
					"one": {
						Build: func(args delta.JsonValue) *store.Query {
							a, _ := args.(*delta.JsonObject)
							person := jsonString(a, "person")
							key := jsonString(a, "key")
							return store.NewQuery(ValuesTable).
								Where(func(r, _ store.ColumnRefs) store.Condition {
									return store.And(store.Eq(r["person"], person), store.Eq(r["key"], key))
								})
						},
					},
				},
			)

			return contracts.MembersImplementation{
				Queries: map[string]map[string]contracts.NamedQuery[delta.JsonValue, delta.JsonValue]{
					"values": valuesQueries,
				},
				Methods: map[string]contracts.MethodFunction{
					"set": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, ok := args.(*delta.JsonObject)
						if !ok || obj == nil {
							return nil, invalidArgsWithMessage("preferences: set requires object arguments", Message(MsgSaveFailed))
						}
						person := jsonString(obj, "person")
						key := jsonString(obj, "key")
						version := jsonInt(obj.Value("version"))
						val := obj.Value("value")

						_, err := self.Tx(func(tx documents.Tx) (any, error) {
							old, err := tx.Get(values, map[string]any{"person": person, "key": key})
							if err != nil {
								return nil, err
							}
							if old != nil && jsonInt(old["version"]) > version {
								return nil, invalidArgsWithMessage(
									"preferences: stored value is from a newer version",
									Message(MsgSaveFailed),
								)
							}
							declared, _ := declarations.Value().(*OrderedMap[string, TableItem[PreferenceDeclaration]])
							var initialItem TableItem[PreferenceDeclaration]
							var hasDecl bool
							if declared != nil {
								initialItem, hasDecl = declared.Get(key)
							}
							if err := tx.Check(func(_ store.CheckRead) error {
								curDeclared, _ := declarations.Value().(*OrderedMap[string, TableItem[PreferenceDeclaration]])
								var curItem TableItem[PreferenceDeclaration]
								var curHas bool
								if curDeclared != nil {
									curItem, curHas = curDeclared.Get(key)
								}
								if !hasDecl || !curHas ||
									initialItem.Value.Version != version ||
									curItem.Value.Version != initialItem.Value.Version ||
									curItem.Plugin != initialItem.Plugin {
									return invalidArgsWithMessage(
										"preferences: key is unregistered or its version changed",
										Message(MsgSaveFailed),
									)
								}
								if err := CheckSchemaValue(initialItem.Value.Schema, val); err != nil {
									return invalidArgsWithMessage(
										"preferences: value does not match its declaration",
										Message(MsgSaveFailed),
									)
								}
								return nil
							}); err != nil {
								return nil, err
							}
							if err := tx.Put(values, map[string]any{
								"person":  person,
								"key":     key,
								"version": version,
								"value":   val,
							}); err != nil {
								return nil, err
							}
							return nil, nil
						}, ctx)
						if err != nil {
							return nil, err
						}
						return nil, nil
					},
				},
			}, nil
		}),
		host.ServeOptions{},
	)
}

func jsonString(obj *delta.JsonObject, key string) string {
	if obj == nil {
		return ""
	}
	s, _ := obj.Value(key).(string)
	return s
}

func jsonInt(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case int64:
		return int(x)
	case float64:
		return int(x)
	case json.Number:
		n, _ := x.Int64()
		return int(n)
	default:
		return 0
	}
}

// ---------------------------------------------------------------------------
// Durable atomic JSON file-backed preference store (FileStore)
// ---------------------------------------------------------------------------

// FileStore persists per-person preference documents and keyed preferences
// atomically as JSON files under a directory, with schema/default/version
// checks and change subscription notifications.
type FileStore struct {
	mu      sync.Mutex
	dir     string
	now     func() time.Time
	nextSub uint64
	keySubs map[personKey]map[uint64]func(PreferenceValue)
	docSubs map[string]map[uint64]func(PreferencesDoc)
}

type personKey struct {
	person string
	key    string
}

type persistedKeyedFile struct {
	Entries map[string]PreferenceValue `json:"entries"`
}

// NewFileStore constructs a FileStore persisting under dir.
func NewFileStore(dir string) *FileStore {
	return &FileStore{
		dir:     dir,
		now:     func() time.Time { return time.Now().UTC() },
		keySubs: make(map[personKey]map[uint64]func(PreferenceValue)),
		docSubs: make(map[string]map[uint64]func(PreferencesDoc)),
	}
}

// GetDoc loads person's PreferencesDoc, falling back to defaults when missing or invalid.
func (s *FileStore) GetDoc(person string) (PreferencesDoc, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadDocLocked(person)
}

// PutDoc validates and atomically persists doc for person, notifying subscribers.
func (s *FileStore) PutDoc(person string, doc PreferencesDoc) (PreferencesDoc, error) {
	normalized, err := ValidateAndNormalizePreferencesDoc(doc)
	if err != nil {
		return PreferencesDoc{}, err
	}
	s.mu.Lock()
	normalized.UpdatedAt = s.now().UTC().Format(time.RFC3339)
	if err := writeJSONViaTempAtomic(s.dir, SafePreferenceFileKey(person)+".json", normalized); err != nil {
		s.mu.Unlock()
		return PreferencesDoc{}, err
	}
	subs := s.copyDocSubsLocked(person)
	s.mu.Unlock()

	for _, cb := range subs {
		cb(normalized)
	}
	return normalized, nil
}

// PatchDoc loads person's current PreferencesDoc, applies patch, persists atomically,
// and notifies subscribers.
func (s *FileStore) PatchDoc(person string, patch PreferencesDocPatch) (PreferencesDoc, error) {
	s.mu.Lock()
	cur, err := s.loadDocLocked(person)
	if err != nil {
		s.mu.Unlock()
		return PreferencesDoc{}, err
	}
	next, err := ApplyPreferencesDocPatch(cur, patch)
	if err != nil {
		s.mu.Unlock()
		return PreferencesDoc{}, err
	}
	next.UpdatedAt = s.now().UTC().Format(time.RFC3339)
	if err := writeJSONViaTempAtomic(s.dir, SafePreferenceFileKey(person)+".json", next); err != nil {
		s.mu.Unlock()
		return PreferencesDoc{}, err
	}
	subs := s.copyDocSubsLocked(person)
	s.mu.Unlock()

	for _, cb := range subs {
		cb(next)
	}
	return next, nil
}

// ResetDoc resets person's PreferencesDoc back to DefaultPreferencesDoc and notifies subscribers.
func (s *FileStore) ResetDoc(person string) (PreferencesDoc, error) {
	return s.PutDoc(person, DefaultPreferencesDoc())
}

// SubscribeDoc registers a callback invoked whenever person's PreferencesDoc changes.
// Returns an unsubscribe function.
func (s *FileStore) SubscribeDoc(person string, cb func(PreferencesDoc)) func() {
	if cb == nil {
		return func() {}
	}
	s.mu.Lock()
	s.nextSub++
	id := s.nextSub
	m := s.docSubs[person]
	if m == nil {
		m = make(map[uint64]func(PreferencesDoc))
		s.docSubs[person] = m
	}
	m[id] = cb
	s.mu.Unlock()
	return func() {
		s.mu.Lock()
		if m := s.docSubs[person]; m != nil {
			delete(m, id)
			if len(m) == 0 {
				delete(s.docSubs, person)
			}
		}
		s.mu.Unlock()
	}
}

// Get reads the effective value for decl belonging to person.
// Stored rows from older versions are migrated on read without rewriting the stored file.
func (s *FileStore) Get(person string, decl PreferenceDeclaration) (PreferenceValue, error) {
	if err := validateDeclaration(decl); err != nil {
		return PreferenceValue{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := s.loadKeyedLocked(person)
	if err != nil {
		return PreferenceValue{}, err
	}
	stored, has := entries[decl.Name]
	if !has {
		return PreferenceValue{Version: decl.Version, Value: decl.Default}, nil
	}
	return effectivePreference(decl, &stored), nil
}

// Set validates version and schema, prevents downgrades, atomically persists, and notifies subscribers.
func (s *FileStore) Set(person string, decl PreferenceDeclaration, version int, value any) (PreferenceValue, error) {
	if err := validateDeclaration(decl); err != nil {
		return PreferenceValue{}, err
	}
	if version != decl.Version {
		return PreferenceValue{}, invalidArgsWithMessage("preferences: version mismatch", Message(MsgSaveFailed))
	}
	if !IsJSONValue(value) || CheckSchemaValue(decl.Schema, value) != nil {
		return PreferenceValue{}, invalidArgsWithMessage("preferences: value does not match its declaration", Message(MsgSaveFailed))
	}

	s.mu.Lock()
	entries, err := s.loadKeyedLocked(person)
	if err != nil {
		s.mu.Unlock()
		return PreferenceValue{}, err
	}
	if old, has := entries[decl.Name]; has && old.Version > version {
		s.mu.Unlock()
		return PreferenceValue{}, invalidArgsWithMessage("preferences: stored value is from a newer version", Message(MsgSaveFailed))
	}
	next := PreferenceValue{Version: version, Value: value}
	entries[decl.Name] = next
	if err := writeJSONViaTempAtomic(s.dir, s.keyedFileName(person), persistedKeyedFile{Entries: entries}); err != nil {
		s.mu.Unlock()
		return PreferenceValue{}, err
	}
	subs := s.copyKeySubsLocked(person, decl.Name)
	s.mu.Unlock()

	for _, cb := range subs {
		cb(next)
	}
	return next, nil
}

// Reset removes a stored keyed preference (or resets it to decl.Default) and notifies subscribers.
func (s *FileStore) Reset(person string, decl PreferenceDeclaration) (PreferenceValue, error) {
	if err := validateDeclaration(decl); err != nil {
		return PreferenceValue{}, err
	}
	s.mu.Lock()
	entries, err := s.loadKeyedLocked(person)
	if err != nil {
		s.mu.Unlock()
		return PreferenceValue{}, err
	}
	delete(entries, decl.Name)
	if err := writeJSONViaTempAtomic(s.dir, s.keyedFileName(person), persistedKeyedFile{Entries: entries}); err != nil {
		s.mu.Unlock()
		return PreferenceValue{}, err
	}
	next := PreferenceValue{Version: decl.Version, Value: decl.Default}
	subs := s.copyKeySubsLocked(person, decl.Name)
	s.mu.Unlock()

	for _, cb := range subs {
		cb(next)
	}
	return next, nil
}

// Patch reads the current effective value for decl, computes the next value via patchFn,
// validates against decl.Schema, persists atomically, and notifies subscribers.
func (s *FileStore) Patch(person string, decl PreferenceDeclaration, patchFn func(current any) (any, error)) (PreferenceValue, error) {
	if err := validateDeclaration(decl); err != nil {
		return PreferenceValue{}, err
	}
	if patchFn == nil {
		return PreferenceValue{}, errors.New("preferences: patch function is nil")
	}
	s.mu.Lock()
	entries, err := s.loadKeyedLocked(person)
	if err != nil {
		s.mu.Unlock()
		return PreferenceValue{}, err
	}
	var storedPtr *PreferenceValue
	if st, has := entries[decl.Name]; has {
		if st.Version > decl.Version {
			s.mu.Unlock()
			return PreferenceValue{}, invalidArgsWithMessage("preferences: stored value is from a newer version", Message(MsgSaveFailed))
		}
		storedPtr = &st
	}
	cur := effectivePreference(decl, storedPtr)
	patched, err := patchFn(cur.Value)
	if err != nil {
		s.mu.Unlock()
		return PreferenceValue{}, err
	}
	if !IsJSONValue(patched) || CheckSchemaValue(decl.Schema, patched) != nil {
		s.mu.Unlock()
		return PreferenceValue{}, invalidArgsWithMessage("preferences: value does not match its declaration", Message(MsgSaveFailed))
	}
	next := PreferenceValue{Version: decl.Version, Value: patched}
	entries[decl.Name] = next
	if err := writeJSONViaTempAtomic(s.dir, s.keyedFileName(person), persistedKeyedFile{Entries: entries}); err != nil {
		s.mu.Unlock()
		return PreferenceValue{}, err
	}
	subs := s.copyKeySubsLocked(person, decl.Name)
	s.mu.Unlock()

	for _, cb := range subs {
		cb(next)
	}
	return next, nil
}

// Subscribe registers a callback for changes to (person, key) and returns an unsubscribe function.
func (s *FileStore) Subscribe(person, key string, cb func(PreferenceValue)) func() {
	if cb == nil {
		return func() {}
	}
	pk := personKey{person: person, key: key}
	s.mu.Lock()
	s.nextSub++
	id := s.nextSub
	m := s.keySubs[pk]
	if m == nil {
		m = make(map[uint64]func(PreferenceValue))
		s.keySubs[pk] = m
	}
	m[id] = cb
	s.mu.Unlock()
	return func() {
		s.mu.Lock()
		if m := s.keySubs[pk]; m != nil {
			delete(m, id)
			if len(m) == 0 {
				delete(s.keySubs, pk)
			}
		}
		s.mu.Unlock()
	}
}

func (s *FileStore) keyedFileName(person string) string {
	return SafePreferenceFileKey(person) + ".keys.json"
}

func (s *FileStore) loadKeyedLocked(person string) (map[string]PreferenceValue, error) {
	path := filepath.Join(s.dir, s.keyedFileName(person))
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return make(map[string]PreferenceValue), nil
		}
		return nil, err
	}
	var parsed persistedKeyedFile
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	if parsed.Entries == nil {
		return make(map[string]PreferenceValue), nil
	}
	return parsed.Entries, nil
}

func (s *FileStore) loadDocLocked(person string) (PreferencesDoc, error) {
	doc := DefaultPreferencesDoc()
	path := filepath.Join(s.dir, SafePreferenceFileKey(person)+".json")
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return doc, nil
		}
		return doc, err
	}
	var stored PreferencesDoc
	if err := json.Unmarshal(raw, &stored); err != nil {
		return doc, nil
	}
	if stored.Version != CurrentPreferencesVersion {
		return doc, nil
	}
	if stored.Theme == "system" || stored.Theme == "light" || stored.Theme == "dark" {
		doc.Theme = stored.Theme
	}
	if stored.Density == "comfortable" || stored.Density == "compact" {
		doc.Density = stored.Density
	}
	if stored.Locale == "en" || stored.Locale == "de" || stored.Locale == "system" {
		doc.Locale = stored.Locale
	}
	doc.Notifications = stored.Notifications
	doc.UpdatedAt = stored.UpdatedAt
	return doc, nil
}

func (s *FileStore) copyDocSubsLocked(person string) []func(PreferencesDoc) {
	m := s.docSubs[person]
	if len(m) == 0 {
		return nil
	}
	out := make([]func(PreferencesDoc), 0, len(m))
	for _, cb := range m {
		out = append(out, cb)
	}
	return out
}

func (s *FileStore) copyKeySubsLocked(person, key string) []func(PreferenceValue) {
	m := s.keySubs[personKey{person: person, key: key}]
	if len(m) == 0 {
		return nil
	}
	out := make([]func(PreferenceValue), 0, len(m))
	for _, cb := range m {
		out = append(out, cb)
	}
	return out
}

func writeJSONViaTempAtomic(dir, filename string, v any) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	tmpFile, err := createPrivatePreferenceTemp(dir)
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmpFile.Write(raw); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}
	target := filepath.Join(dir, filename)
	if err := os.Rename(tmpPath, target); err != nil {
		return err
	}
	cleanup = false
	return nil
}
