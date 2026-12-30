package surfaces

import (
	"errors"
	"reflect"
	"testing"

	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// pi: packages/chord/test/surfaces/reloads.test.ts

func TestReloadStateMovesBeforeAndAfterApplyingAndOnFailure(t *testing.T) {
	h, err := host.CreateHost(host.HostOptions{OnError: func(host.HostError) {}})
	if err != nil {
		t.Fatal(err)
	}
	defer closed(t, h.Close(bg))

	reader := ReloadStateOf(h)
	if got := reader.Read(); got != (ReloadState{Revision: 0, Applying: false}) {
		t.Fatalf("initial = %+v, want {0 false}", got)
	}
	var seen []ReloadState
	unsub := reader.Subscribe(func() { seen = append(seen, reader.Read()) })
	defer unsub()

	val, err := Applying(h, func() (string, error) {
		if got := reader.Read(); got != (ReloadState{Revision: 1, Applying: true}) {
			t.Errorf("during apply = %+v, want {1 true}", got)
		}
		return "ok", nil
	})
	if err != nil || val != "ok" {
		t.Fatalf("Applying = %q, %v; want ok, nil", val, err)
	}
	if got := reader.Read(); got != (ReloadState{Revision: 2, Applying: false}) {
		t.Fatalf("after apply = %+v, want {2 false}", got)
	}

	boom := errors.New("boom")
	_, err = Applying(h, func() (struct{}, error) { return struct{}{}, boom })
	if !errors.Is(err, boom) {
		t.Fatalf("Applying error = %v, want boom", err)
	}
	if got := reader.Read(); got != (ReloadState{Revision: 4, Applying: false}) {
		t.Fatalf("after failed apply = %+v, want {4 false}", got)
	}
	want := []ReloadState{
		{Revision: 1, Applying: true},
		{Revision: 2, Applying: false},
		{Revision: 3, Applying: true},
		{Revision: 4, Applying: false},
	}
	if !reflect.DeepEqual(seen, want) {
		t.Fatalf("seen = %+v, want %+v", seen, want)
	}
}
