// This file ports upstream apps/p4/src/install.ts: locating p4's files across
// its three layouts (source checkout src/, release bundle dist/main.js, and
// compiled API dist/src/install.js), session worker V8 flags, PLUGIN_API, and
// reading p4's version from package.json.
package roamcore

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// WorkerLaunchSpec describes how a session worker starts (upstream Files.worker).
type WorkerLaunchSpec struct {
	Entry    string
	ExecArgv []string
}

// Files describes where p4's files live for a given install layout (upstream Files).
type Files struct {
	Root       string
	Installed  bool
	Plugins    string
	Worker     WorkerLaunchSpec
	Web        string
	Command    []string
	Supervisor []string
}

// PluginAPIFiles describes the contract files published by PLUGIN_API.
type PluginAPIFiles struct {
	Dir        string
	Modules    []string
	Conditions []string
}

// PluginAPI is p4's API descriptor as plugin builds take it (upstream PLUGIN_API).
type PluginAPI struct {
	Name     string
	Versions []string
	Files    PluginAPIFiles
}

// SourceFlags are the Node flags a source checkout's processes need.
var SourceFlags = []string{
	"--conditions=source",
	"--disable-warning=ExperimentalWarning",
}

// BuiltFlag is the Node flag a built worker needs.
const BuiltFlag = "--disable-warning=ExperimentalWarning"

// WorkerV8Flags are the V8 memory flags a session worker runs with
// (upstream apps/p4/src/install.ts:79-86).
var WorkerV8Flags = []string{
	"--liftoff-only",
	"--optimize-for-size",
	"--max-semi-space-size=4",
	"--gc-memory-reducer-start-delay-ms=8000",
	"--managed-zone-memory",
	"--expose-gc",
}

// FilesOf finds p4's files from file, the path of the install module itself
// (upstream apps/p4/src/install.ts:36-60):
//   - A ".ts" path is a source checkout (<root>/src/install.ts).
//   - A ".js" path under dist/src/ (<root>/dist/src/install.js) steps up two
//     directories to <root>.
//   - A ".js" path under dist/ (<root>/dist/main.js) steps up one directory to <root>.
func FilesOf(file string) Files {
	dir := filepath.Dir(file)
	var root string
	if filepath.Base(dir) == "src" && filepath.Base(filepath.Dir(dir)) == "dist" {
		root = filepath.Dir(filepath.Dir(dir))
	} else {
		root = filepath.Dir(dir)
	}

	if strings.HasSuffix(file, ".ts") {
		workerArgv := make([]string, 0, len(SourceFlags)+len(WorkerV8Flags))
		workerArgv = append(workerArgv, SourceFlags...)
		workerArgv = append(workerArgv, WorkerV8Flags...)

		cmd := make([]string, 0, len(SourceFlags)+1)
		cmd = append(cmd, SourceFlags...)
		cmd = append(cmd, filepath.Join(root, "src", "bin.ts"))

		sup := make([]string, 0, len(SourceFlags)+1)
		sup = append(sup, SourceFlags...)
		sup = append(sup, filepath.Join(root, "src", "supervisor.ts"))

		return Files{
			Root:      root,
			Installed: false,
			Plugins:   filepath.Join(root, "plugins"),
			Worker: WorkerLaunchSpec{
				Entry:    filepath.Join(root, "src", "worker.ts"),
				ExecArgv: workerArgv,
			},
			Web:        filepath.Join(root, "src", "web", "page.tsx"),
			Command:    cmd,
			Supervisor: sup,
		}
	}

	dist := filepath.Join(root, "dist")
	workerArgv := make([]string, 0, 1+len(WorkerV8Flags))
	workerArgv = append(workerArgv, BuiltFlag)
	workerArgv = append(workerArgv, WorkerV8Flags...)

	return Files{
		Root:      root,
		Installed: true,
		Plugins:   filepath.Join(root, "plugins"),
		Worker: WorkerLaunchSpec{
			Entry:    filepath.Join(dist, "worker.js"),
			ExecArgv: workerArgv,
		},
		Web:        filepath.Join(dist, "src", "web", "page.js"),
		Command:    []string{filepath.Join(dist, "p4.js")},
		Supervisor: []string{filepath.Join(dist, "supervisor.js")},
	}
}

// PluginAPIFor builds PLUGIN_API for an install rooted at root, resolving
// symlinks just like upstream's realpathSync(FILES.root).
func PluginAPIFor(root string) (PluginAPI, error) {
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return PluginAPI{}, fmt.Errorf("pig-roam: resolve install root %q: %w", root, err)
	}
	return PluginAPI{
		Name:     API.Name,
		Versions: slices.Clone(API.Versions),
		Files: PluginAPIFiles{
			Dir:        real,
			Modules:    []string{"server", "worker", "web", "testing"},
			Conditions: []string{"source"},
		},
	}, nil
}

// VersionFrom reads p4's version from <root>/package.json (upstream version()).
func VersionFrom(root string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(root, "package.json"))
	if err != nil {
		return "", err
	}
	var pkg struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(raw, &pkg); err != nil {
		return "", fmt.Errorf("pig-roam: parse package.json: %w", err)
	}
	return pkg.Version, nil
}
