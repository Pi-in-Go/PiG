package roamapi

import (
	"context"

	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/store"
)

// Worker API v1 runtime & registries (apps/p4/src/api/v1/worker.ts).

// CodemodeConfig holds where code mode's worker entry lives.
type CodemodeConfig struct {
	Worker string
}

// WorkerRuntime holds a session worker's process values served via pi.worker-runtime v1.
type WorkerRuntime struct {
	Session  SessionID
	Host     host.Host
	Store    store.Store
	Dir      string
	IdleMs   int64
	Codemode CodemodeConfig
	Close    func()
	End      func()
	AtEnd    func(step func(ctx context.Context) error) (unregister func())
	Ending   func() bool
}

// Worker registries declared by upstream apps/p4/src/api/v1/worker.ts.
var (
	WorkerRuntimeRegistry = mustRegistry[never, *WorkerRuntime]("pi.worker-runtime", 1)
	WorkerBusyRegistry    = mustRegistry[int, int]("pi.worker-busy", 1)
)
