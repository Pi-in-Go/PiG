// SPDX-License-Identifier: MIT

package subprocess

import (
	"bytes"
	"fmt"
	"net/url"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/extensions/sdk/json"
	"github.com/Pi-in-Go/PiG/internal/sessionentry"
)

func TestNodeLegacyCompactionReceivesWholeBranch(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal(err)
	}
	path, err := filepath.Abs("runtime-node/runtime.mjs")
	if err != nil {
		t.Fatal(err)
	}
	runtimeURL := (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String()
	before := sessionentry.DecodeSessionEntry([]byte("{\"id\":\"old\",\"parentId\":null,\"timestamp\":\"2026-01-01T00:00:00Z\",\"type\":\"custom\",\"customType\":\"test.snapshot\",\"data\":{\"opaque\":\"retained for extension\"}}"))
	after := sessionentry.DecodeSessionEntry([]byte("{\"id\":\"kept\",\"parentId\":\"old\",\"timestamp\":\"2026-01-01T00:00:00Z\",\"type\":\"custom\",\"customType\":\"test.snapshot\",\"data\":{\"opaque\":\"current\"}}"))
	wire, err := json.Marshal(extension.SessionBeforeCompactEvent{Type: "session_before_compact", BranchEntries: []extension.SessionEntry{before, after}, Reason: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	script := fmt.Sprintf("import { Runtime } from %q; import fs from 'node:fs'; const runtime = new Runtime('/ext/legacy.mjs'); let seen; runtime.on('session_before_compact', e => { seen=e.branchEntries; }); runtime.conn={respond:()=>{}}; await runtime.handleRequest(1,{method:'event',event:'session_before_compact',handler_id:1,args:JSON.parse(fs.readFileSync(0,'utf8'))},{}); if(seen?.map(({id,data})=>id+':'+data.opaque).join('|')!=='old:retained for extension|kept:current') throw new Error('legacy branch payload or order changed');", runtimeURL)
	cmd := exec.Command(node, "--input-type=module", "--eval", script)
	cmd.Stdin = bytes.NewReader(wire)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("legacy hook Node codec: %v\n%s", err, out)
	}
}
