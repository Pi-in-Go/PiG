package app

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins"
)

func TestLazyServerRequestDuringFirstLoad(t *testing.T) {
	entered := make(chan struct{})
	var once sync.Once
	s := startTestApp(t, nil, func(o *AppOptions) {
		o.LazyNode = true
		o.Node.OnOutput = func(_ plugins.NodeStream, b []byte) {
			if strings.Contains(string(b), "starting-late-server") {
				once.Do(func() { close(entered) })
			}
		}
	})
	writePlugin(t, s.root, "late", "@test/late", map[string]string{"server.ts": `import {defineFacet,constant,remote,hostKind,str} from "@test/app/v1";
 const Server=hostKind("server");
 const Late=remote("test.late",{version:1,params:{},hostAddress:()=>Server(),state:{message:str()}});
 console.error("starting-late-server");
 Atomics.wait(new Int32Array(new SharedArrayBuffer(4)),0,0,500);
 export default defineFacet(host=>host.serve(Late,()=>({message:constant("ready")})));`})
	typ := mustRemote("test.late", contracts.RemoteDeclaration{Version: 1, Params: contracts.Params{}, HostAddress: func(*delta.JsonObject) (contracts.Address, error) { return Server.Address(nil), nil }, State: []contracts.RemoteStateEntry{contracts.StateEntry("message", contracts.Str())}})
	ctx, cancel := context.WithTimeout(background, 15*time.Second)
	defer cancel()
	c := s.app.Plugins.Component
	built, err := c.Build([]string{"@test/late"}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	step, err := s.app.ServerStep()
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		res, err := c.Rollout([]plugins.RolloutStep{step}, built, ctx)
		if res.Stopped != nil {
			err = res.Stopped.Error
		}
		done <- err
	}()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("plugin never started")
	}
	ref, err := s.app.Host.Get(ctx, typ, delta.NewJsonObject(0), host.GetOptions{})
	if loadErr := <-done; loadErr != nil {
		t.Fatal(loadErr)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer ref.Release()
	if got := member(t, ref, "message"); got != "ready" {
		t.Fatal(got)
	}
}
