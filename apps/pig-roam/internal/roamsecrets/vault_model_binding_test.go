package roamsecrets

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	chordsqlitenode "github.com/Pi-in-Go/PiG/chord/sqlite/node"
)

const modelNoneToken = "none"

var (
	modelVaults     = []string{"v1", "v2", "v3"}
	modelMigSources = []string{modelNoneToken, "v1", "v2", "v3"}
	modelStages     = []string{"NONE", "PREPARING", "VERIFIED", "SWITCHED"}
	modelCommands   = []string{"prepare", "verify", "switch", "cancel", "complete"}
	modelBools      = []bool{false, true}
)

type keyForKey struct {
	primary    string
	migSrc     string
	queryVault string
}

type migrateKey struct {
	stage     string
	cmd       string
	sameVault bool
}

type vaultModelTables struct {
	keyFor  map[keyForKey]bool
	migrate map[migrateKey]bool
}

func testFingerprint(vault string) string {
	sum := sha256.Sum256([]byte("vault-model-binding:" + vault))
	return hex.EncodeToString(sum[:])
}

func mustMarshalJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("json.Marshal(%T): %v", v, err)
	}
	return b
}

func parseStrictBool(s string) (bool, error) {
	switch s {
	case "true":
		return true, nil
	case "false":
		return false, nil
	default:
		return false, fmt.Errorf("invalid strict bool token %q (want \"true\" or \"false\")", s)
	}
}

func loadVaultModelTables(t *testing.T, tablePath string) vaultModelTables {
	t.Helper()

	f, err := os.Open(tablePath)
	if err != nil {
		t.Fatalf("open exported TLA+ table %s: %v", tablePath, err)
	}
	defer f.Close()

	wantKeyFor := len(modelVaults) * len(modelMigSources) * len(modelVaults)
	wantMigrate := len(modelStages) * len(modelCommands) * len(modelBools)
	tables := vaultModelTables{
		keyFor:  make(map[keyForKey]bool, wantKeyFor),
		migrate: make(map[migrateKey]bool, wantMigrate),
	}

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case strings.HasPrefix(line, "KEYFOR|"):
			parts := strings.Split(line, "|")
			if len(parts) != 5 {
				t.Fatalf("malformed KEYFOR row %q: got %d fields, want 5", line, len(parts))
			}
			primary, migSrc, queryVault := parts[1], parts[2], parts[3]
			if !slices.Contains(modelVaults, primary) || !slices.Contains(modelMigSources, migSrc) || !slices.Contains(modelVaults, queryVault) {
				t.Fatalf("out-of-domain KEYFOR row %q", line)
			}
			wantOK, err := parseStrictBool(parts[4])
			if err != nil {
				t.Fatalf("KEYFOR row %q: %v", line, err)
			}
			key := keyForKey{primary: primary, migSrc: migSrc, queryVault: queryVault}
			if _, dup := tables.keyFor[key]; dup {
				t.Fatalf("duplicate KEYFOR row for %+v", key)
			}
			tables.keyFor[key] = wantOK

		case strings.HasPrefix(line, "MIGRATE|"):
			parts := strings.Split(line, "|")
			if len(parts) != 5 {
				t.Fatalf("malformed MIGRATE row %q: got %d fields, want 5", line, len(parts))
			}
			stage, cmd := parts[1], parts[2]
			if !slices.Contains(modelStages, stage) || !slices.Contains(modelCommands, cmd) {
				t.Fatalf("out-of-domain MIGRATE row %q", line)
			}
			sameVault, err := parseStrictBool(parts[3])
			if err != nil {
				t.Fatalf("MIGRATE sameVault in row %q: %v", line, err)
			}
			wantOK, err := parseStrictBool(parts[4])
			if err != nil {
				t.Fatalf("MIGRATE wantOK in row %q: %v", line, err)
			}
			key := migrateKey{stage: stage, cmd: cmd, sameVault: sameVault}
			if _, dup := tables.migrate[key]; dup {
				t.Fatalf("duplicate MIGRATE row for %+v", key)
			}
			tables.migrate[key] = wantOK

		case strings.HasPrefix(line, "KEYFOR") || strings.HasPrefix(line, "MIGRATE"):
			t.Fatalf("malformed table row %q", line)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("scan %s: %v", tablePath, err)
	}

	for _, primary := range modelVaults {
		for _, migSrc := range modelMigSources {
			for _, queryVault := range modelVaults {
				key := keyForKey{primary: primary, migSrc: migSrc, queryVault: queryVault}
				if _, ok := tables.keyFor[key]; !ok {
					t.Fatalf("missing KEYFOR row for %+v", key)
				}
			}
		}
	}
	if len(tables.keyFor) != wantKeyFor {
		t.Fatalf("KEYFOR key count = %d, want %d", len(tables.keyFor), wantKeyFor)
	}

	for _, stage := range modelStages {
		for _, cmd := range modelCommands {
			for _, sameVault := range modelBools {
				key := migrateKey{stage: stage, cmd: cmd, sameVault: sameVault}
				if _, ok := tables.migrate[key]; !ok {
					t.Fatalf("missing MIGRATE row for %+v", key)
				}
			}
		}
	}
	if len(tables.migrate) != wantMigrate {
		t.Fatalf("MIGRATE key count = %d, want %d", len(tables.migrate), wantMigrate)
	}

	return tables
}

func selectionForStage(t *testing.T, stage string, v1, v2 RegisteredVault) VaultSelection {
	t.Helper()
	p1 := v1
	p2 := v2
	switch stage {
	case "NONE":
		return VaultSelection{PrimaryVault: &p1}
	case "PREPARING":
		return VaultSelection{
			PrimaryVault:    &p1,
			ActiveMigration: &ActiveMigration{Target: &MigrationTarget{Vault: p2.Vault, Fingerprint: nil}},
		}
	case "VERIFIED":
		fp := p2.Fingerprint
		return VaultSelection{
			PrimaryVault:    &p1,
			ActiveMigration: &ActiveMigration{Target: &MigrationTarget{Vault: p2.Vault, Fingerprint: &fp}},
		}
	case "SWITCHED":
		return VaultSelection{
			PrimaryVault:    &p2,
			ActiveMigration: &ActiveMigration{Source: &p1},
		}
	default:
		t.Fatalf("unsupported stage %q", stage)
		return VaultSelection{}
	}
}

func changeForMigrate(cmd string, sameVault bool, v1, v2 RegisteredVault) VaultSelectionChange {
	target := v2
	if sameVault {
		target = v1
	}
	ch := VaultSelectionChange{Kind: cmd}
	switch cmd {
	case "prepare":
		ch.Vault = target.Vault
	case "verify":
		tgt := target
		ch.Target = &tgt
	}
	return ch
}

func expectedPostState(t *testing.T, cmd string, v1, v2 RegisteredVault) VaultSelection {
	t.Helper()
	switch cmd {
	case "prepare":
		return selectionForStage(t, "PREPARING", v1, v2)
	case "verify":
		return selectionForStage(t, "VERIFIED", v1, v2)
	case "switch":
		return selectionForStage(t, "SWITCHED", v1, v2)
	case "cancel":
		return selectionForStage(t, "NONE", v1, v2)
	case "complete":
		return selectionForStage(t, "NONE", v2, v1)
	default:
		t.Fatalf("unsupported cmd %q", cmd)
		return VaultSelection{}
	}
}

func assertSecretErrorCode(t *testing.T, err error, want SecretErrorCode, contextDesc string) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: expected error %q, got nil", contextDesc, want)
	}
	var pe *data.PluginError
	if !errors.As(err, &pe) || pe == nil {
		t.Fatalf("%s: expected *data.PluginError(%q), got %T (%v)", contextDesc, want, err, err)
	}
	if pe.Code != PluginID(string(want)) {
		t.Fatalf("%s: error code = %q, want %q", contextDesc, pe.Code, PluginID(string(want)))
	}
}

func assertCustodyReadability(t *testing.T, sel VaultSelection, contextDesc string) {
	t.Helper()
	for _, v := range modelVaults {
		var want *RegisteredVault
		if sel.PrimaryVault != nil && sel.PrimaryVault.Vault == v {
			want = sel.PrimaryVault
		} else if sel.ActiveMigration != nil && sel.ActiveMigration.Source != nil && sel.ActiveMigration.Source.Vault == v {
			want = sel.ActiveMigration.Source
		}

		got, err := KeyFor(sel, v)
		if want != nil {
			if err != nil {
				t.Fatalf("%s: KeyFor(%q) failed unexpectedly: %v", contextDesc, v, err)
			}
			if got != *want {
				t.Fatalf("%s: KeyFor(%q) = %+v, want %+v", contextDesc, v, got, *want)
			}
		} else {
			assertSecretErrorCode(t, err, ErrAccessDenied, fmt.Sprintf("%s: KeyFor(%q)", contextDesc, v))
			if got != (RegisteredVault{}) {
				t.Fatalf("%s: KeyFor(%q) returned non-zero %+v on error", contextDesc, v, got)
			}
		}
	}
}

func openLiveCustodyStore(t *testing.T, ctx context.Context, initialPrimary RegisteredVault) *host.Reference {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "custody.sqlite")
	db, err := chordsqlitenode.OpenNodeSqliteDatabase(dbPath, chordsqlitenode.NodeSqliteDatabaseOptions{})
	if err != nil {
		t.Fatalf("OpenNodeSqliteDatabase: %v", err)
	}
	cs, err := store.OpenStore(store.SqliteBackend(db), ctx, store.StoreOptions{})
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	srvAddr := base.ServerAddress()
	h, err := host.CreateHost(host.HostOptions{
		Address:      &srvAddr,
		Principal:    base.ServerPrincipalValue,
		PrincipalKey: base.PrincipalKeyFunc,
		Store:        cs,
	})
	if err != nil {
		_ = cs.Close(ctx)
		t.Fatalf("CreateHost: %v", err)
	}
	t.Cleanup(func() {
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
	})

	facet := host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
		return ServeEncryptedValueStore(fh)
	})
	report, err := h.Load([]host.HostFacet{{Name: PluginName, Facet: facet}}, ctx)
	if err != nil || len(report.Failed) > 0 {
		t.Fatalf("Load EncryptedValueStore: err=%v failed=%+v", err, report.Failed)
	}

	storeRef, err := h.Get(ctx, EncryptedValueStore, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		t.Fatalf("Get EncryptedValueStore: %v", err)
	}
	t.Cleanup(storeRef.Release)

	if _, err := storeRef.Call("registerKey", delta.JsonObjectOf(
		"vault", initialPrimary.Vault,
		"fingerprint", initialPrimary.Fingerprint,
	), ctx); err != nil {
		t.Fatalf("registerKey(%+v): %v", initialPrimary, err)
	}
	return storeRef
}

func readLiveVaultSelection(t *testing.T, ctx context.Context, storeRef *host.Reference) VaultSelection {
	t.Helper()
	raw, err := storeRef.Call("vaultSelection", delta.NewJsonObject(0), ctx)
	if err != nil {
		t.Fatalf("live vaultSelection: %v", err)
	}
	obj, ok := raw.(*delta.JsonObject)
	if !ok {
		t.Fatalf("live vaultSelection returned %T, want *delta.JsonObject", raw)
	}
	sel, ok := vaultSelectionFromJSON(obj)
	if !ok {
		t.Fatalf("vaultSelectionFromJSON failed on %+v", obj)
	}
	return sel
}

func advanceLive(t *testing.T, ctx context.Context, storeRef *host.Reference, ch VaultSelectionChange) {
	t.Helper()
	if _, err := storeRef.Call("advance", vaultSelectionChangeToJSON(ch), ctx); err != nil {
		t.Fatalf("live advance(%+v): %v", ch, err)
	}
}

func resetLiveCustodyToStage(t *testing.T, ctx context.Context, storeRef *host.Reference, stage string, v1, v2 RegisteredVault) VaultSelection {
	t.Helper()
	cur := readLiveVaultSelection(t, ctx, storeRef)
	if cur.ActiveMigration != nil {
		if cur.ActiveMigration.Target != nil {
			advanceLive(t, ctx, storeRef, VaultSelectionChange{Kind: "cancel"})
		} else if cur.ActiveMigration.Source != nil {
			advanceLive(t, ctx, storeRef, VaultSelectionChange{Kind: "complete"})
		}
		cur = readLiveVaultSelection(t, ctx, storeRef)
	}
	if cur.PrimaryVault == nil {
		t.Fatalf("live custody lost primaryVault during reset")
	}
	if cur.PrimaryVault.Vault != v1.Vault {
		p1 := v1
		for _, ch := range []VaultSelectionChange{
			{Kind: "prepare", Vault: p1.Vault},
			{Kind: "verify", Target: &p1},
			{Kind: "switch"},
			{Kind: "complete"},
		} {
			advanceLive(t, ctx, storeRef, ch)
		}
	}

	p2 := v2
	switch stage {
	case "NONE":
	case "PREPARING":
		advanceLive(t, ctx, storeRef, VaultSelectionChange{Kind: "prepare", Vault: p2.Vault})
	case "VERIFIED":
		advanceLive(t, ctx, storeRef, VaultSelectionChange{Kind: "prepare", Vault: p2.Vault})
		advanceLive(t, ctx, storeRef, VaultSelectionChange{Kind: "verify", Target: &p2})
	case "SWITCHED":
		advanceLive(t, ctx, storeRef, VaultSelectionChange{Kind: "prepare", Vault: p2.Vault})
		advanceLive(t, ctx, storeRef, VaultSelectionChange{Kind: "verify", Target: &p2})
		advanceLive(t, ctx, storeRef, VaultSelectionChange{Kind: "switch"})
	default:
		t.Fatalf("unsupported stage %q", stage)
	}

	got := readLiveVaultSelection(t, ctx, storeRef)
	want := selectionForStage(t, stage, v1, v2)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("live custody setup for stage %s = %+v, want %+v", stage, got, want)
	}
	return got
}

func TestVaultCustodyMatchesExportedTLATableExhaustively(t *testing.T) {
	tablePath := filepath.Join("..", "..", "proof", "tla", "tables", "model_tables.txt")
	tables := loadVaultModelTables(t, tablePath)

	// Exhaustive Cartesian product for KEYFOR: Vaults x (Vaults U {none}) x Vaults.
	for _, primary := range modelVaults {
		for _, migSrc := range modelMigSources {
			for _, queryVault := range modelVaults {
				key := keyForKey{primary: primary, migSrc: migSrc, queryVault: queryVault}
				wantOK := tables.keyFor[key]

				sel := VaultSelection{
					PrimaryVault: &RegisteredVault{Vault: primary, Fingerprint: testFingerprint(primary)},
				}
				if migSrc != modelNoneToken {
					sel.ActiveMigration = &ActiveMigration{
						Source: &RegisteredVault{Vault: migSrc, Fingerprint: testFingerprint(migSrc)},
					}
				}
				beforeJSON := mustMarshalJSON(t, sel)

				gotReg, kerr := KeyFor(sel, queryVault)
				if (kerr == nil) != wantOK {
					t.Fatalf("KeyFor drift from MultiLaneCredentialIsolation.tla for %+v: Go ok=%v (err=%v), TLA+=%v",
						key, kerr == nil, kerr, wantOK)
				}
				if !bytes.Equal(mustMarshalJSON(t, sel), beforeJSON) {
					t.Fatalf("KeyFor mutated input selection for %+v", key)
				}
				if wantOK {
					wantReg := RegisteredVault{Vault: queryVault, Fingerprint: testFingerprint(queryVault)}
					if gotReg != wantReg {
						t.Fatalf("KeyFor(%+v) returned %+v, want %+v", key, gotReg, wantReg)
					}
				} else {
					assertSecretErrorCode(t, kerr, ErrAccessDenied, fmt.Sprintf("KeyFor(%+v)", key))
					if gotReg != (RegisteredVault{}) {
						t.Fatalf("KeyFor(%+v) returned non-zero %+v on error", key, gotReg)
					}
				}
			}
		}
	}

	// Exhaustive Cartesian product for MIGRATE: Stages x Commands x BOOLEAN,
	// verified against both AdvanceVaultSelection and live SQLite EncryptedValueStore custody.
	v1 := RegisteredVault{Vault: modelVaults[0], Fingerprint: testFingerprint(modelVaults[0])}
	v2 := RegisteredVault{Vault: modelVaults[1], Fingerprint: testFingerprint(modelVaults[1])}

	ctx := context.Background()
	storeRef := openLiveCustodyStore(t, ctx, v1)

	for _, stage := range modelStages {
		for _, cmd := range modelCommands {
			for _, sameVault := range modelBools {
				key := migrateKey{stage: stage, cmd: cmd, sameVault: sameVault}
				wantOK := tables.migrate[key]

				sel := selectionForStage(t, stage, v1, v2)
				beforeJSON := mustMarshalJSON(t, sel)
				ch := changeForMigrate(cmd, sameVault, v1, v2)

				// 1. Pure transition function verification.
				gotNext, merr := AdvanceVaultSelection(sel, ch)
				if (merr == nil) != wantOK {
					t.Fatalf("AdvanceVaultSelection drift from MultiLaneCredentialIsolation.tla for %+v: Go ok=%v (err=%v), TLA+=%v",
						key, merr == nil, merr, wantOK)
				}
				if !bytes.Equal(mustMarshalJSON(t, sel), beforeJSON) {
					t.Fatalf("AdvanceVaultSelection mutated input selection for %+v", key)
				}

				var wantNext VaultSelection
				if wantOK {
					wantNext = expectedPostState(t, cmd, v1, v2)
					if _, cerr := CheckedVaultSelection(gotNext); cerr != nil {
						t.Fatalf("AdvanceVaultSelection(%+v) produced invalid custody %+v: %v", key, gotNext, cerr)
					}
					if !reflect.DeepEqual(gotNext, wantNext) {
						t.Fatalf("AdvanceVaultSelection(%+v) custody = %+v, want %+v", key, gotNext, wantNext)
					}
					assertCustodyReadability(t, gotNext, fmt.Sprintf("AdvanceVaultSelection(%+v)", key))
				} else {
					assertSecretErrorCode(t, merr, ErrVaultFailed, fmt.Sprintf("AdvanceVaultSelection(%+v)", key))
					if gotNext != (VaultSelection{}) {
						t.Fatalf("AdvanceVaultSelection(%+v) returned non-zero %+v on error", key, gotNext)
					}
				}

				// 2. Live EncryptedValueStore custody verification (return value + retained SQLite state).
				beforeLive := resetLiveCustodyToStage(t, ctx, storeRef, stage, v1, v2)
				rawNext, liveErr := storeRef.Call("advance", vaultSelectionChangeToJSON(ch), ctx)
				if (liveErr == nil) != wantOK {
					t.Fatalf("live EncryptedValueStore.advance drift for %+v: ok=%v (err=%v), TLA+=%v",
						key, liveErr == nil, liveErr, wantOK)
				}

				retained := readLiveVaultSelection(t, ctx, storeRef)
				if wantOK {
					nextObj, ok := rawNext.(*delta.JsonObject)
					if !ok {
						t.Fatalf("live advance(%+v) returned %T, want *delta.JsonObject", key, rawNext)
					}
					returnedSel, ok := vaultSelectionFromJSON(nextObj)
					if !ok {
						t.Fatalf("live advance(%+v) returned unparseable custody %+v", key, nextObj)
					}
					if !reflect.DeepEqual(returnedSel, wantNext) {
						t.Fatalf("live advance(%+v) returned custody = %+v, want %+v", key, returnedSel, wantNext)
					}
					if !reflect.DeepEqual(retained, wantNext) {
						t.Fatalf("live advance(%+v) retained custody = %+v, want %+v", key, retained, wantNext)
					}
					assertCustodyReadability(t, retained, fmt.Sprintf("live custody(%+v)", key))
				} else {
					assertSecretErrorCode(t, liveErr, ErrVaultFailed, fmt.Sprintf("live advance(%+v)", key))
					if !reflect.DeepEqual(retained, beforeLive) {
						t.Fatalf("live advance(%+v) mutated persisted custody on failure: before=%+v after=%+v",
							key, beforeLive, retained)
					}
				}
			}
		}
	}
}
