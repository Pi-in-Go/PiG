// SPDX-License-Identifier: MIT

package eventwire

import (
	"context"

	"github.com/Pi-in-Go/PiG/extensions/sdk/json"
	"github.com/Pi-in-Go/PiG/internal/sessionentry"
)

// CompactionBranch exposes the active branch snapshot of one session_before_compact dispatch on demand.
// In-process Go handlers hydrate FullEntries when they run; subprocess handlers page RawPage through the host
// when the extension reads event.branchEntries so large branches never exceed the IPC frame limit and handlers
// that only read preparation never transfer the branch.
type CompactionBranch interface {
	FullEntries() ([]sessionentry.SessionEntry, error)
	RawPage(cursor, maxBytes int) (entries []json.RawMessage, nextCursor int, hasMore bool, err error)
}

type compactionBranchKey struct{}

// WithCompactionBranch attaches branch to ctx for the handlers of one session_before_compact dispatch.
func WithCompactionBranch(ctx context.Context, branch CompactionBranch) context.Context {
	if branch == nil {
		return ctx
	}
	return context.WithValue(ctx, compactionBranchKey{}, branch)
}

// CompactionBranchFromContext returns the CompactionBranch attached to ctx, or nil.
func CompactionBranchFromContext(ctx context.Context) CompactionBranch {
	if ctx == nil {
		return nil
	}
	branch, _ := ctx.Value(compactionBranchKey{}).(CompactionBranch)
	return branch
}
