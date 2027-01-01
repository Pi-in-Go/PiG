package plugins

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestCancelledLoadAllowsPluginToFinishWithinStopGrace(t *testing.T) {
	root := tempRoot(t)
	writePlugin(t, root, "slow", "@test/slow", map[string]string{"worker.ts": `export default { setup: () => {
  console.error("started-slow-load");
  Atomics.wait(new Int32Array(new SharedArrayBuffer(4)),0,0,500);
  console.error("finished-slow-load");
 }};`}, nil)
	script := evaluateBuilt(t, root, "@test/slow", "worker", nil)
	ctx, cancel := context.WithTimeout(background, 15*time.Second)
	defer cancel()
	var out lifecycleOutput
	options := out.options()
	options.StopOnLoadAbort = true
	write := options.OnOutput
	options.OnOutput = func(stream NodeStream, chunk []byte) {
		write(stream, chunk)
		if strings.Contains(string(chunk), "started-slow-load") {
			cancel()
		}
	}
	grace := 3 * time.Second
	options.StopGrace = &grace
	node, _, err := NewPluginRuntime(options).Load(RuntimeLoad{Kind: "worker", Scripts: []PluginScript{script}, Principal: workerPrincipal, Peer: serverPrincipal}, ctx)
	if node != nil {
		_ = node.Close(background)
	}
	if got := out.get("stderr"); !strings.Contains(got, "finished-slow-load") {
		t.Fatalf("plugin interrupted within grace: %s (%v)", got, err)
	}
}
