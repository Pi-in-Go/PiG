// This file ports upstream apps/p4/plugins/runner/plugin.ts: the maker of the
// runner plugin's names ("pi.runner.<short>").
package roamcore

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
)

// RunnerPluginName is the runner plugin's namespace ("pi.runner").
const RunnerPluginName = "pi.runner"

// RunnerPlugin is the validated PluginNamespace for pi.runner
// (upstream apps/p4/plugins/runner/plugin.ts:7).
var RunnerPlugin = mustPluginNamespace(RunnerPluginName)

// RunnerPluginID returns "pi.runner.<short>" after validating short.
func RunnerPluginID(short string) (string, error) {
	return RunnerPlugin.ID(short)
}

func mustPluginNamespace(name string) base.PluginNamespace {
	ns, err := base.NewPluginNamespace(name)
	if err != nil {
		panic(fmt.Sprintf("roamcore: plugin namespace %q: %v", name, err))
	}
	return ns
}
