package harness

import (
	"context"
	"sync"

	cm "github.com/Pi-in-Go/PiG/codemode"
	"github.com/Pi-in-Go/PiG/durable"
	durablecodemode "github.com/Pi-in-Go/PiG/durable/codemode"
)

// CODEMODE_HEAP_BYTES is the QuickJS VM heap cap per script: 64 MiB (apps/p4/plugins/harness/codemode.ts:20).
const CODEMODE_HEAP_BYTES = 64 * 1024 * 1024

// lazySandbox defers Sandbox construction until the first script runs (apps/p4/plugins/harness/codemode.ts:38).
type lazySandbox struct {
	mu      sync.Mutex
	make    func() (durablecodemode.Sandbox, error)
	sandbox durablecodemode.Sandbox
}

func (l *lazySandbox) Start(ctx context.Context, code string, options cm.RunOptions) (*cm.Run, error) {
	l.mu.Lock()
	sb := l.sandbox
	if sb == nil {
		var err error
		sb, err = l.make()
		if err != nil {
			l.mu.Unlock()
			return nil, err
		}
		l.sandbox = sb
	}
	l.mu.Unlock()
	return sb.Start(ctx, code, options)
}

// WorkerSandbox constructs a QuickJS codemode Sandbox capped at CODEMODE_HEAP_BYTES
// (apps/p4/plugins/harness/codemode.ts:26).
func WorkerSandbox() (durablecodemode.Sandbox, error) {
	return cm.NewSandbox(cm.SandboxOptions{
		MemoryLimitBytes: CODEMODE_HEAP_BYTES,
	})
}

// SessionCodemode returns Durable's codemode extension with models:false and a lazily-initialized sandbox
// (apps/p4/plugins/harness/codemode.ts:37).
func SessionCodemode(makeSandbox func() (durablecodemode.Sandbox, error)) *durable.Extension {
	if makeSandbox == nil {
		makeSandbox = WorkerSandbox
	}
	modelsFalse := false
	return durablecodemode.CreateExtension(durablecodemode.ToolOptions{
		Models:  &modelsFalse,
		Sandbox: &lazySandbox{make: makeSandbox},
	})
}
