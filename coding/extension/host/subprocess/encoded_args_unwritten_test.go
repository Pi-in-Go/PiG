package subprocess

import (
	"bytes"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/coding/extension/host/inproc"
	sdk "github.com/Pi-in-Go/PiG/extensions/sdk"
	"github.com/Pi-in-Go/PiG/extensions/sdk/json"
)

// D31: Send snapshots a request before queueing it. The fused reader may retain raw JSON long after the host has released the frame and reused its encoder.
func TestFusedReaderOwnsQueuedRequestBytes(t *testing.T) {
	host, ext := newFusedConn()
	defer func() { _ = ext.Close() }()
	conn := NewConn("fused", host)
	observed := make(chan []byte, 1)
	conn.outbound = func(frame []byte) { observed <- bytes.Clone(frame) }
	args := json.RawMessage(` { "text" : "<unchanged>", "list": [1,2,3] } `)
	env := &Envelope{Type: MsgRequest, ID: "r1", Request: &RequestPayload{Method: "event", Event: "turn_end", Args: args}}
	want, err := json.Marshal(env)
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.Send(env); err != nil {
		t.Fatal(err)
	}
	// Reuse the caller's storage before the writer even starts.
	clear(args)
	conn.Start(t.Context())
	var first []byte
	for i := range 100 {
		if i != 0 {
			env.Request.Args = json.RawMessage(`{"other":` + strconv.Itoa(i) + `}`)
			if err := conn.Send(env); err != nil {
				t.Fatal(err)
			}
		}
		payload, separate, err := ext.ReadFrameParts()
		if err != nil {
			t.Fatal(err)
		}
		select {
		case got := <-observed:
			if !bytes.Equal(got, payload) || separate != nil {
				t.Fatalf("round %d: observer %s, reader %s and %s", i, got, payload, separate)
			}
		default:
			t.Fatalf("round %d: frame reached reader before observer", i)
		}
		if i == 0 {
			first = payload
		}
		if !bytes.Equal(first, want) {
			t.Fatalf("round %d: retained request %s, want %s", i, first, want)
		}
	}
}

// An SDK receiving parts and a peer reading bytes see the same argument, including its member order. A nested edit goes back to the runner but cannot change the input or the next dispatch's memoized value.
func TestFusedProviderEventOwnershipAndObservation(t *testing.T) {
	for _, mode := range []string{"parts", "bytes"} {
		t.Run(mode, func(t *testing.T) {
			const event = "before_provider_request"
			host := NewHost(t.TempDir())
			defer host.Shutdown("done")
			var mu sync.Mutex
			var order []string
			record := func(s string) {
				mu.Lock()
				order = append(order, s)
				mu.Unlock()
			}
			host.invocationObserver = func(name, kind string, _ int) {
				if kind == event {
					record("invoke:" + name)
				}
			}
			host.SetOutboundObserver(func(name string, data []byte) {
				var env Envelope
				if err := json.Unmarshal(data, &env); err != nil {
					t.Error(err)
				} else if r := env.Request; r != nil && r.Event == event {
					record(name + ":" + string(r.Args))
				}
			})
			e := sdk.New("probe")
			e.OnEvent(event, func(ctx sdk.Context, data map[string]any) (any, error) {
				payload := data["payload"].(map[string]any)
				nested := payload["z"].(map[string]any)
				record(strings.Join(ctx.ObjectKeys(payload), ",") + ":" + nested["text"].(string))
				nested["text"] = "edited"
				return nil, nil
			})
			loaded, err := host.LoadInProcess(t.Context(), ExtConfig{Name: "probe", Enabled: true}, func(nc net.Conn) error {
				if mode == "bytes" {
					nc = struct{ net.Conn }{nc}
				}
				return e.RunWithConn(nc)
			})
			if err != nil {
				t.Fatal(err)
			}
			runner := inproc.NewRunner([]extension.Extension{*loaded}, t.TempDir())
			const input = ` { "z": {"text":"<&>"}, "a": 1.00 } `
			raw := json.RawMessage(input)
			for range 2 {
				out, err := runner.EmitBeforeProviderRequest(t.Context(), raw)
				got, _ := out.(json.RawMessage)
				if err != nil || string(got) != `{"z":{"text":"edited"},"a":1}` || string(raw) != input {
					t.Fatalf("request %s, reply %s, err %v", raw, got, err)
				}
			}
			want := []string{"invoke:probe", `probe:{"type":"before_provider_request","payload":{"z":{"text":"\u003c\u0026\u003e"},"a":1.00}}`, "z,a:<&>"}
			mu.Lock()
			defer mu.Unlock()
			if !slices.Equal(order, append(want, want...)) {
				t.Fatalf("deliveries: %q, want two rounds of %q", order, want)
			}
		})
	}
}
