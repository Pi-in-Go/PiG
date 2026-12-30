// This file ports upstream apps/p4/src/codemode-worker.ts: the release worker
// thread entry for code-mode scripts (dist/codemode-worker.js beside the
// session worker bundle), which delegates to @earendil-works/pi-codemode/worker.
package roamcore

import (
	"context"
	"fmt"
	"net/url"
	"path"
	"strings"
)

// CodemodeWorkerModule is the upstream module imported by codemode-worker.ts.
const CodemodeWorkerModule = "@earendil-works/pi-codemode/worker"

// CodemodeWorkerFile is the bundled filename emitted beside dist/worker.js in a release.
const CodemodeWorkerFile = "codemode-worker.js"

// CodemodeWorkerEntry describes the release code-mode worker entry point.
type CodemodeWorkerEntry struct {
	Module string
	File   string
}

// DefaultCodemodeWorkerEntry returns the canonical code-mode worker entry metadata.
func DefaultCodemodeWorkerEntry() CodemodeWorkerEntry {
	return CodemodeWorkerEntry{
		Module: CodemodeWorkerModule,
		File:   CodemodeWorkerFile,
	}
}

// CodemodeWorkerURL resolves the code-mode worker URL from the session worker's
// module URL (upstream apps/p4/src/worker.ts:142):
//   - From source (ending in ".ts"): returns "" so pi-codemode resolves its own worker file.
//   - From a built release (e.g. file:///.../dist/worker.js or /.../dist/worker.js):
//     resolves "./codemode-worker.js" beside the worker bundle.
func CodemodeWorkerURL(workerModuleURL string) string {
	if strings.HasSuffix(workerModuleURL, ".ts") || workerModuleURL == "" {
		return ""
	}
	if u, err := url.Parse(workerModuleURL); err == nil && u.Scheme != "" {
		ref, _ := url.Parse("./" + CodemodeWorkerFile)
		return u.ResolveReference(ref).String()
	}
	dir := path.Dir(strings.ReplaceAll(workerModuleURL, "\\", "/"))
	if dir == "." {
		return CodemodeWorkerFile
	}
	return path.Join(dir, CodemodeWorkerFile)
}

// RunCodemodeWorker invokes the configured QuickJS/codemode worker runtime.
func RunCodemodeWorker(ctx context.Context, run func(context.Context, CodemodeWorkerEntry) error) error {
	if run == nil {
		return fmt.Errorf("pig-roam: codemode worker runner is required")
	}
	return run(ctx, DefaultCodemodeWorkerEntry())
}
