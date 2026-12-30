package surfaces

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/evanw/esbuild/pkg/api"

	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins/build"
	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins/model"
)

// Ports packages/chord/src/node/surfaces/node-base.ts. A Node entry's base code as a record (decision "Workers start
// from the base code the server booted with"; design §21, the reload loop): the files of its static import graph with
// their bytes' hashes, scanned without writing or running anything, and the rule for code loaded before the scan read
// it (EditedSince).

// Gone is what a record holds for a file a static import names that does not resolve: a hash no bytes have.
const Gone = "gone since the code was loaded"

// Edited is what EditedSince records for a file changed after its code was loaded: a hash no bytes have.
const Edited = "changed since the code was loaded"

// futureSlack is how far in the future a file's timestamp may be and still count as an edit since the load: clock skew.
const futureSlack = 5 * time.Second

// NodeBaseInputs scans the files of the static import graph of Node code started from entry with conditions, with their
// bytes' hashes. A static import of a file (`./x.ts`) that does not resolve is recorded as Gone; a dynamic import or a
// package that does not resolve is left out; installed packages (under `node_modules`) are left out. Rejects with
// esbuild's failure for anything else (a file it cannot parse), or when ctx is cancelled.
func NodeBaseInputs(entry string, conditions []string, ctx context.Context) (model.BaseInputs, error) {
	if ctx != nil && ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	absEntry, err := filepath.Abs(entry)
	if err != nil {
		return nil, err
	}
	recorder := build.NewRecorder()
	var mu sync.Mutex
	gone := map[string]string{}

	result := api.Build(api.BuildOptions{
		EntryPoints:       []string{absEntry},
		Write:             false,
		Bundle:            true,
		Format:            api.FormatESModule,
		Platform:          api.PlatformNode,
		Conditions:        slices.Clone(conditions),
		MainFields:        []string{"main"},
		TsconfigRaw:       "{}",
		IgnoreAnnotations: true,
		Plugins:           []api.Plugin{staticGraphPlugin(&mu, gone), recorder.Plugin()},
		LogLevel:          api.LogLevelSilent,
	})
	if ctx != nil && ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	if len(result.Errors) > 0 {
		return nil, errors.New(strings.Join(api.FormatMessages(result.Errors, api.FormatMessagesOptions{Kind: api.ErrorMessage}), "\n"))
	}
	inputs := recorder.Inputs()
	mu.Lock()
	for path, hash := range gone {
		if _, exists := inputs[path]; !exists {
			inputs[path] = hash
		}
	}
	mu.Unlock()
	return inputs, nil
}

// EditedSince returns inputs with every file changed since since (milliseconds since the Unix epoch: when its code was
// loaded; its mtime or ctime after it) recorded as Edited. Per timestamp: one later than now (plus clock skew slack) is
// no edit since; a file neither of whose timestamps is in range keeps its hash.
func EditedSince(inputs model.BaseInputs, since int64) model.BaseInputs {
	sinceTime := time.UnixMilli(since)
	latest := time.Now().Add(futureSlack) //portlint:allow clock Pi's `Date.now() + FUTURE_SLACK_MS` of editedSince
	out := make(model.BaseInputs, len(inputs))
	for path, hash := range inputs {
		info, err := os.Stat(path)
		if err != nil {
			// Gone: its first comparison finds it so.
			out[path] = hash
			continue
		}
		edited := false
		for _, stamp := range []time.Time{info.ModTime(), ctimeOf(info)} {
			if stamp.After(sinceTime) && !stamp.After(latest) {
				edited = true
				break
			}
		}
		if edited {
			out[path] = Edited
		} else {
			out[path] = hash
		}
	}
	return out
}

type nodeBaseResolving struct{}

// staticGraphPlugin is the scan's resolution: an import resolving under a node_modules directory is left out
// (external); a static import of a file that does not resolve is recorded in gone as Gone and left out; any other
// import that does not resolve is left out; the rest resolves as esbuild does.
func staticGraphPlugin(mu *sync.Mutex, gone map[string]string) api.Plugin {
	return api.Plugin{
		Name: "chord-node-base-static-graph",
		Setup: func(b api.PluginBuild) {
			b.OnResolve(api.OnResolveOptions{Filter: ".*"}, func(args api.OnResolveArgs) (api.OnResolveResult, error) {
				if args.PluginData == (nodeBaseResolving{}) || args.Kind == api.ResolveEntryPoint || isNodeBuiltin(args.Path) {
					return api.OnResolveResult{}, nil
				}
				resolved := b.Resolve(args.Path, api.ResolveOptions{
					Kind:       args.Kind,
					Importer:   args.Importer,
					ResolveDir: args.ResolveDir,
					PluginData: nodeBaseResolving{},
				})
				if len(resolved.Errors) > 0 {
					isFile := strings.HasPrefix(args.Path, ".") || filepath.IsAbs(args.Path)
					if isFile && args.Kind == api.ResolveJSImportStatement {
						target := args.Path
						if !filepath.IsAbs(target) {
							target = filepath.Join(args.ResolveDir, target)
						}
						target = filepath.Clean(target)
						mu.Lock()
						gone[target] = Gone
						mu.Unlock()
					}
					return api.OnResolveResult{Path: args.Path, External: true}, nil
				}
				if resolved.External || slices.Contains(strings.Split(resolved.Path, string(os.PathSeparator)), "node_modules") {
					return api.OnResolveResult{Path: args.Path, External: true}, nil
				}
				return api.OnResolveResult{
					Path:        resolved.Path,
					Namespace:   resolved.Namespace,
					SideEffects: api.SideEffectsTrue,
				}, nil
			})
		},
	}
}

func isNodeBuiltin(specifier string) bool {
	if strings.HasPrefix(specifier, "node:") {
		return true
	}
	name := specifier
	if idx := strings.IndexByte(name, '/'); idx >= 0 {
		name = name[:idx]
	}
	switch name {
	case "assert", "async_hooks", "buffer", "child_process", "cluster", "console", "constants",
		"crypto", "dgram", "diagnostics_channel", "dns", "domain", "events", "fs", "http", "http2",
		"https", "inspector", "module", "net", "os", "path", "perf_hooks", "process", "punycode",
		"querystring", "readline", "repl", "sqlite", "stream", "string_decoder", "sys", "test",
		"timers", "tls", "trace_events", "tty", "url", "util", "v8", "vm", "wasi", "worker_threads", "zlib":
		return true
	}
	return false
}
