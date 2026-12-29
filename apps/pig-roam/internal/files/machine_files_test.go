package files

import (
	"context"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamapi"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/state"
)

func TestMachineFilesAdmissionStates(t *testing.T) {
	ref := new(host.Reference)
	refusal := data.Forbidden("Use withdrawn")
	for _, tc := range []struct {
		state host.RefState
		want  string
	}{
		{host.RefState{Kind: host.RefStateLoading}, "loading"},
		{host.RefState{Kind: host.RefStateLive}, "ready"},
		{host.RefState{Kind: host.RefStateEnded, Error: refusal}, "refused"},
		{host.RefState{Kind: host.RefStateFailed, Cause: data.FailureCause{Kind: data.FailureDenied, Error: refusal}}, "refused"},
		{host.RefState{Kind: host.RefStateFailed, Cause: data.FailureCause{Kind: data.FailureBroken, Error: refusal}}, "refused"},
		{host.RefState{Kind: host.RefStateFailed, Cause: data.FailureCause{Kind: data.FailureWaiting, Error: refusal}}, "loading"},
		{host.RefState{Kind: host.RefStateFailed, Cause: data.FailureCause{Kind: data.FailureTransient, Error: refusal}}, "loading"},
	} {
		got := filesAtState(ref, &tc.state)
		if got.Kind != tc.want || (got.Files == ref) != (tc.want == "ready") || (got.Error == refusal) != (tc.want == "refused") {
			t.Errorf("state %+v: %+v", tc.state, got)
		}
	}
}

type refusedFilesHost struct{ calls int }

func (h *refusedFilesHost) Hold(context.Context, *contracts.Contract, any, host.GetOptions) (*host.Reference, error) {
	h.calls++
	return nil, data.Forbidden("not allowed")
}

func TestMachineFilesNoChoiceAndRefusalLifetime(t *testing.T) {
	h := &refusedFilesHost{}
	store := roamapi.NewHeldStore(h, roamapi.HeldOptions{})
	pending := HoldMachineFiles(store, "session", "")
	if pending.Snapshot().Kind != "loading" || pending.State() != nil || h.calls != 0 {
		t.Fatal("took a hold before machine was known")
	}
	pending.Release()
	bad := HoldMachineFiles(store, "session", "../machine")
	if bad.Snapshot().Kind != "refused" || h.calls != 0 {
		t.Fatal("invalid machine reached the host")
	}
	bad.Release()
	a := HoldMachineFiles(store, "session", "machine")
	b := HoldMachineFiles(store, "session", "machine")
	if got := a.Snapshot(); got.Kind != "refused" || got.Error == nil || got.Error != b.Snapshot().Error || h.calls != 1 {
		t.Fatalf("refusal not shared: %+v, calls %d", got, h.calls)
	}
	a.Release()
	a.Release()
	b.Release()
	again := HoldMachineFiles(store, "session", "machine")
	defer again.Release()
	if h.calls != 2 {
		t.Fatal("refusal outlived the last reader")
	}
}

func TestMachineFilesSessionIsolationAndViewer(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	address := base.ServerAddress()
	h, err := host.CreateHost(host.HostOptions{
		Address: &address, Principal: base.PersonPrincipal("reader", "Reader", "signin"),
		OnError: func(e host.HostError) { t.Errorf("files host: %+v", e) },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close(context.Background())
	facet := host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
		admit := func(params *delta.JsonObject, _ data.Principal, _ host.AdmitSelf) (chord.Watchable[delta.JsonValue], error) {
			decision := host.Deny("not available here")
			if params.Value("workspace") == "allowed" && params.Value("machine") == "device" {
				decision = host.Allow(delta.JsonObjectOf())
			}
			return host.Expose(state.NewConstant(decision)), nil
		}
		return fh.Serve(FilesContract, host.AdmittedFactory(func(_ *delta.JsonObject, _ data.Principal, _ host.AdmittedValue, _ host.Self) (contracts.MembersImplementation, error) {
			methods := map[string]contracts.MethodFunction{
				"read": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
					if args.(*delta.JsonObject).Value("path") == "/binary" {
						return delta.JsonObjectOf("kind", "download", "size", 4), nil
					}
					return delta.JsonObjectOf("kind", "text", "text", "", "size", 0), nil
				},
				"download": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
					a := args.(*delta.JsonObject)
					return delta.JsonObjectOf("url", DownloadRoutePath("allowed", "device", a.Value("path").(string))+"?expires="+a.Value("lasts").(string)), nil
				},
				"page": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
					return delta.JsonObjectOf("url", PageRoutePath("allowed", "device", args.(*delta.JsonObject).Value("path").(string))), nil
				},
			}
			for _, name := range []string{"home", "info", "entries", "search", "complete", "upload", "attach", "entry"} {
				methods[name] = func(delta.JsonValue, context.Context) (delta.JsonValue, error) {
					return nil, data.Forbidden("viewer cannot call " + name)
				}
			}
			return contracts.MembersImplementation{Methods: methods}, nil
		}), host.ServeOptions{Admit: admit})
	})
	if report, err := h.Load([]host.HostFacet{{Name: PluginName, Facet: facet}}, ctx); err != nil || len(report.Failed) != 0 {
		t.Fatalf("load: %+v, %v", report, err)
	}
	store := roamapi.NewHeldStore(h, roamapi.HeldOptions{})
	acquire := func(session base.SessionId) *MachineFilesHold {
		t.Helper()
		lease := HoldMachineFiles(store, session, "device")
		if lease.State() == nil {
			t.Fatalf("hold refused: %v", lease.Snapshot().Error)
		}
		if _, err := roamapi.Until(ctx, lease.State(), func(s *host.RefState) bool { return s.Kind != host.RefStateLoading }); err != nil {
			t.Fatal(err)
		}
		return lease
	}
	a := acquire("allowed")
	defer a.Release()
	b := acquire("allowed")
	defer b.Release()
	denied := acquire("denied")
	defer denied.Release()
	if got := denied.Snapshot(); got.Kind != "refused" || got.Files != nil || got.Error == nil {
		t.Fatalf("shared another session's access: %+v", got)
	}
	live := a.Snapshot()
	if live.Kind != "ready" || live.Files == nil || live.Files != b.Snapshot().Files {
		t.Fatalf("missing shared reference: %+v", live)
	}
	a.Release()
	if a.Snapshot().Files != nil || b.Snapshot().Files != live.Files {
		t.Fatal("giving back one lease affected the other")
	}
	file := NewViewedFile(live.Files, FileEntry{Name: "empty.html", Path: "/empty.html"})
	if text, err := file.Text(ctx); err != nil || text == nil || *text != "" {
		t.Fatalf("empty text: %v, %v", text, err)
	}
	if text, err := NewViewedFile(live.Files, FileEntry{Path: "/binary"}).Text(ctx); err != nil || text != nil {
		t.Fatalf("download-only: %v, %v", text, err)
	}
	if url, err := file.URL(ctx, LastsDay); err != nil || url != DownloadRoutePrefix+"/allowed/device/empty.html?expires=day" {
		t.Fatalf("download: %q, %v", url, err)
	}
	if url, err := file.Page(ctx); err != nil || url != PageRoutePrefix+"/allowed/device/empty.html" {
		t.Fatalf("page: %q, %v", url, err)
	}
}
