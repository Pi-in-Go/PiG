package testingkit

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamapi"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	chordhttp "github.com/Pi-in-Go/PiG/chord/nextnode/http"
	"github.com/Pi-in-Go/PiG/chord/sqlite/node"
	"github.com/Pi-in-Go/PiG/telemetry"
)

// ThingsHost: test host with SQLite ChordStore, Things world, and optional
// in-memory telemetry & HTTP component (apps/p4/src/api/v1/testing/things-host.ts).

// Recording selects whether ThingsHost records telemetry measurements in memory.
type Recording string

const (
	RecordingRecorded Recording = "recorded"
	RecordingNone     Recording = "none"
)

// ThingsHostOptions configures NewThingsHost.
type ThingsHostOptions struct {
	At        string
	Recording Recording
	HTTP      bool
	Without   []string
}

// ThingsHost is a running test host backed by SQLite and an in-memory *things.World.
type ThingsHost struct {
	Host     host.Host
	World    *things.World
	Path     string
	dir      string
	store    *store.ChordStore
	db       *node.NodeSqliteDatabase
	httpSrv  *chordhttp.HttpComponent
	recorder *telemetry.InMemoryTelemetryContext
	facets   []host.HostFacet
	mu       sync.Mutex
	Errors   []host.HostError
	stopped  bool
}

// NewThingsHost creates a Server host with the things layer, minimal ServerRuntime,
// and extra facets loaded on a SQLite store (at opts.At or a fresh temp dir).
func NewThingsHost(ctx context.Context, more []host.HostFacet, opts ThingsHostOptions) (*ThingsHost, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	recording := opts.Recording
	if recording == "" {
		recording = RecordingRecorded
	}
	dir, err := os.MkdirTemp("", "p4-things-*")
	if err != nil {
		return nil, err
	}
	dbPath := opts.At
	if dbPath == "" {
		dbPath = filepath.Join(dir, "store.sqlite")
	}
	db, err := node.OpenNodeSqliteDatabase(dbPath, node.NodeSqliteDatabaseOptions{})
	if err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	chordStore, err := store.OpenStore(store.SqliteBackend(db), ctx, store.StoreOptions{})
	if err != nil {
		_ = db.Close()
		_ = os.RemoveAll(dir)
		return nil, err
	}

	world, err := things.NewWorldFromDB(db)
	if err != nil {
		_ = chordStore.Close(ctx)
		_ = db.Close()
		_ = os.RemoveAll(dir)
		return nil, err
	}

	var recorder *telemetry.InMemoryTelemetryContext
	var telemCtx telemetry.TelemetryContext = telemetry.NoopTelemetryContext
	if recording == RecordingRecorded {
		recorder = telemetry.NewInMemoryTelemetryContext()
		telemCtx = recorder
	}

	th := &ThingsHost{
		World:    world,
		Path:     dbPath,
		dir:      dir,
		store:    chordStore,
		db:       db,
		recorder: recorder,
	}

	srvAddr := roamapi.ServerAddress()
	h, err := host.CreateHost(host.HostOptions{
		Address:      &srvAddr,
		Principal:    base.ServerPrincipalValue,
		PrincipalKey: base.PrincipalKeyFunc,
		Store:        chordStore,
		Telemetry:    telemCtx,
		ReadyTimeout: durationPtr(5 * time.Second),
		OnError: func(he host.HostError) {
			th.mu.Lock()
			th.Errors = append(th.Errors, he)
			th.mu.Unlock()
		},
	})
	if err != nil {
		_ = world.Close()
		_ = chordStore.Close(ctx)
		_ = db.Close()
		_ = os.RemoveAll(dir)
		return nil, err
	}
	th.Host = h

	hasRuntime := false
	for _, f := range more {
		if f.Name == "pi.server" {
			hasRuntime = true
			break
		}
	}
	var facets []host.HostFacet
	if opts.HTTP {
		httpComp := chordhttp.CreateHttp(h, chordhttp.HttpOptions{}, ctx)
		th.httpSrv = httpComp
		facets = append(facets, host.HostFacet{Name: "chord.http", Facet: httpComp.Facet()})
	}
	facets = append(facets, host.HostFacet{Name: "pi.things", Facet: things.ServerFacet(world, nil)})
	if !hasRuntime {
		facets = append(facets, host.HostFacet{
			Name: "pi.server",
			Facet: roamapi.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
				return fh.Serve(base.EraseRegistry(roamapi.ServerRuntimeRegistry), registries.RegistryProvider[any, any]{
					Compose: func(_ registries.RegistryTable[any], _ registries.ComposeContext) (any, error) {
						return &roamapi.ServerRuntime{
							Machine: roamapi.MachineInfo{User: "ann", Hostname: "test"},
						}, nil
					},
				}, host.ServeOptions{})
			}),
		})
	}
	facets = append(facets, more...)

	without := make(map[string]bool, len(opts.Without))
	for _, name := range opts.Without {
		without[name] = true
	}
	filtered := make([]host.HostFacet, 0, len(facets))
	for _, f := range facets {
		if !without[f.Name] {
			filtered = append(filtered, f)
		}
	}
	th.facets = filtered

	report, err := h.Load(filtered, ctx)
	if err != nil {
		_ = th.Close(context.Background())
		return nil, err
	}
	if len(report.Failed) > 0 {
		_ = th.Close(context.Background())
		return nil, fmt.Errorf("thingsHost: plugins failed: %s: %v", report.Failed[0].Plugin, report.Failed[0].Error)
	}
	return th, nil
}

// Count returns the sum of telemetry metric name recorded so far.
func (th *ThingsHost) Count(name string) (float64, error) {
	if th.recorder == nil {
		return 0, errors.New("thingsHost: a host without the recorder counts nothing")
	}
	var sum float64
	for _, m := range th.recorder.GetMetrics() {
		if m.Name == name {
			sum += m.Value
		}
	}
	return sum, nil
}

// Reload reloads facet name (or replaces it if replacement is non-nil).
func (th *ThingsHost) Reload(name string, ctx context.Context, replacement ...host.Facet) error {
	next := make([]host.HostFacet, len(th.facets))
	copy(next, th.facets)
	for i, f := range next {
		if f.Name == name {
			if len(replacement) > 0 && replacement[0] != (host.Facet{}) {
				next[i].Facet = replacement[0]
			} else {
				next[i].Facet = f.Facet.Renew()
			}
		}
	}
	report, err := th.Host.Reload(next, ctx, host.ReloadOptions{})
	if err != nil {
		return err
	}
	if len(report.Failed) > 0 {
		return fmt.Errorf("thingsHost: reload failed: %s: %v", report.Failed[0].Plugin, report.Failed[0].Error)
	}
	th.facets = next
	return nil
}

// Stop closes the host and store while keeping the SQLite file on disk.
func (th *ThingsHost) Stop(ctx context.Context) error {
	th.mu.Lock()
	if th.stopped {
		th.mu.Unlock()
		return nil
	}
	th.stopped = true
	th.mu.Unlock()

	var errs []error
	if th.httpSrv != nil {
		th.httpSrv.Close(ctx)
	}
	if th.Host != nil {
		if err := th.Host.Close(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	if th.World != nil {
		if err := th.World.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	if th.store != nil {
		if err := th.store.Close(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	if th.db != nil {
		if err := th.db.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Crash closes the store before the host to simulate an unclean process exit.
func (th *ThingsHost) Crash(ctx context.Context) error {
	th.mu.Lock()
	if th.stopped {
		th.mu.Unlock()
		return nil
	}
	th.stopped = true
	th.mu.Unlock()

	if th.store != nil {
		_ = th.store.Close(ctx)
	}
	if th.Host != nil {
		_ = th.Host.Close(ctx)
	}
	if th.World != nil {
		_ = th.World.Close()
	}
	if th.db != nil {
		_ = th.db.Close()
	}
	return nil
}

// Close stops the host and removes its temporary directory.
func (th *ThingsHost) Close(ctx context.Context) error {
	stopErr := th.Stop(ctx)
	rmErr := os.RemoveAll(th.dir)
	return errors.Join(stopErr, rmErr)
}

// StoredRows reads every row from table in the things store SQLite file at path.
func StoredRows(path, table string) ([]map[string]any, error) {
	db, err := node.NewDatabaseSync(path, node.DatabaseSyncOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()

	if strings.ContainsAny(table, `"';`) {
		return nil, fmt.Errorf("storedRows: invalid table name %q", table)
	}
	p4Table := "p4.things." + table
	chordTable := "pi.things.store:pi.things." + table
	target := chordTable
	if checkStmt, checkErr := db.Prepare(`SELECT name FROM sqlite_master WHERE type = 'table' AND name = ?`); checkErr == nil {
		if row, gErr := checkStmt.Get(p4Table); gErr == nil && row != nil {
			target = p4Table
		}
	}
	stmt, err := db.Prepare(fmt.Sprintf(`SELECT * FROM "%s"`, target))
	if err != nil {
		return nil, err
	}
	return stmt.All()
}

// StoredRuns counts unsettled persisted job runs for job in the SQLite file at path.
func StoredRuns(path, job string) (int, error) {
	db, err := node.NewDatabaseSync(path, node.DatabaseSyncOptions{ReadOnly: true})
	if err != nil {
		return 0, err
	}
	defer func() { _ = db.Close() }()

	stmt, err := db.Prepare(
		`SELECT COUNT(*) AS n FROM chord_documents WHERE owner = 'pi.things.store' AND namespace = 'chord.jobs' AND kind = ? AND retired_at IS NULL`,
	)
	if err != nil {
		return 0, err
	}
	row, err := stmt.Get(job)
	if err != nil {
		return 0, err
	}
	if row == nil {
		return 0, nil
	}
	switch v := row["n"].(type) {
	case int64:
		return int(v), nil
	case float64:
		return int(v), nil
	case int:
		return v, nil
	default:
		return 0, nil
	}
}

func durationPtr(d time.Duration) *time.Duration { return &d }
