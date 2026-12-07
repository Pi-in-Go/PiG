package sdk

import (
	"bytes"
	"errors"
	"slices"
	"testing"

	"github.com/MichaelKinsy/PiG/extensions/sdk/json"
)

func TestBatch3ContextMethodsOverHostWire(t *testing.T) {
	ext := New("batch3")
	var (
		themePersistOK, themeNoPersistOK bool
		gotTier                          string
		gotMaxTurns                      int
		gotSteering, gotFollowUp         []string
		removedSteer, removedFollow      bool
		clipData                         []byte
		clipMime                         string
		emptyClipData                    []byte
		emptyClipMime                    string
		overlayErr                       error
	)
	ext.Command("run", "", func(ctx Context, _ string) error {
		themePersistOK, _ = ctx.SetTheme("dark")
		themeNoPersistOK, _ = ctx.SetTheme("light", SetThemeOptions{NoPersist: true})

		if err := ctx.SetMaxTurns(2); err != nil {
			return err
		}
		var err error
		if gotMaxTurns, err = ctx.GetMaxTurns(); err != nil {
			return err
		}

		if err := ctx.SetServiceTier("priority"); err != nil {
			return err
		}
		if gotTier, err = ctx.GetServiceTier(); err != nil {
			return err
		}

		if gotSteering, err = ctx.GetSteeringMessages(); err != nil {
			return err
		}
		if gotFollowUp, err = ctx.GetFollowUpMessages(); err != nil {
			return err
		}
		if removedSteer, err = ctx.RemoveSteeringMessage(0); err != nil {
			return err
		}
		if removedFollow, err = ctx.RemoveFollowUpMessage(1); err != nil {
			return err
		}
		if err := ctx.ClearSteeringQueue(); err != nil {
			return err
		}
		if err := ctx.ClearFollowUpQueue(); err != nil {
			return err
		}

		if clipData, clipMime, err = ctx.ReadClipboardImage(); err != nil {
			return err
		}
		if emptyClipData, emptyClipMime, err = ctx.ReadClipboardImage(); err != nil {
			return err
		}

		_, overlayErr = ctx.Custom(staticComponent{}, RemoteOverlayOptions{Overlay: true, TimeoutMs: 25})
		return nil
	})

	host, _, done := surfaceHost(t, ext, &readyMsg{Cwd: "/tmp", Width: 80, State: json.RawMessage(`{"hasUI":true}`)})
	host.writeEnvelope(t, envelope{Type: msgRequest, ID: "req-1", Request: &requestMsg{Method: "command", Tool: "run"}})

	var seenThemeArgs []map[string]any
	var seenOverlayTimeout float64
	clipCalls := 0
	for {
		env := host.readEnvelope(t)
		if env.Type == msgResponse {
			if env.Response.Error != nil {
				t.Fatalf("command error = %+v", env.Response.Error)
			}
			break
		}
		if env.Type != msgCall {
			continue
		}
		args := decodeArgs(t, env.Call.Args)
		var res string
		switch env.Call.Method {
		case "ui.setTheme":
			seenThemeArgs = append(seenThemeArgs, args)
			res = `{"success":true}`
		case "setRunMaxTurns":
			if args["maxTurns"] != float64(2) {
				t.Fatalf("setRunMaxTurns args = %v", args)
			}
			res = `{}`
		case "getRunMaxTurns":
			res = `{"maxTurns":2}`
		case "setServiceTier":
			if args["serviceTier"] != "priority" {
				t.Fatalf("setServiceTier args = %v", args)
			}
			res = `{}`
		case "getServiceTier":
			res = `{"serviceTier":"priority"}`
		case "getSteeringMessages":
			res = `{"messages":["s0","s1"]}`
		case "getFollowUpMessages":
			res = `{"messages":["f0","f1"]}`
		case "removeSteeringMessage":
			if args["index"] != float64(0) {
				t.Fatalf("removeSteeringMessage args = %v", args)
			}
			res = `{"removed":true}`
		case "removeFollowUpMessage":
			if args["index"] != float64(1) {
				t.Fatalf("removeFollowUpMessage args = %v", args)
			}
			res = `{"removed":true}`
		case "clearSteeringQueue", "clearFollowUpQueue":
			res = `{}`
		case "readClipboardImage":
			clipCalls++
			if clipCalls == 1 {
				res = `{"data":"iVBORw==","mimeType":"image/png"}`
			} else {
				res = `{}`
			}
		case "ui.custom":
			seenOverlayTimeout, _ = args["timeoutMs"].(float64)
			res = `{"ok":true,"timedOut":true}`
		default:
			t.Fatalf("unexpected host call %q", env.Call.Method)
		}
		host.writeEnvelope(t, envelope{Type: msgCallResult, ID: env.ID, CallResult: &callResultMsg{Result: json.RawMessage(res)}})
	}
	surfaceShutdown(t, host, done)

	if !themePersistOK || !themeNoPersistOK || len(seenThemeArgs) != 2 {
		t.Fatalf("themes: persist=%v noPersist=%v args=%v", themePersistOK, themeNoPersistOK, seenThemeArgs)
	}
	if _, hasPersist := seenThemeArgs[0]["persist"]; hasPersist {
		t.Fatalf("default SetTheme should omit persist, got %v", seenThemeArgs[0])
	}
	if seenThemeArgs[1]["persist"] != false {
		t.Fatalf("NoPersist SetTheme persist = %v, want false", seenThemeArgs[1]["persist"])
	}
	if gotMaxTurns != 2 {
		t.Fatalf("GetMaxTurns = %d, want 2", gotMaxTurns)
	}
	if gotTier != "priority" {
		t.Fatalf("GetServiceTier = %q, want priority", gotTier)
	}
	if !slices.Equal(gotSteering, []string{"s0", "s1"}) || !slices.Equal(gotFollowUp, []string{"f0", "f1"}) {
		t.Fatalf("queues = %v / %v", gotSteering, gotFollowUp)
	}
	if !removedSteer || !removedFollow {
		t.Fatalf("removed = %v / %v", removedSteer, removedFollow)
	}
	if !bytes.Equal(clipData, []byte{0x89, 0x50, 0x4e, 0x47}) || clipMime != "image/png" {
		t.Fatalf("clipboard image = (%x, %q)", clipData, clipMime)
	}
	if len(emptyClipData) != 0 || emptyClipMime != "" {
		t.Fatalf("empty clipboard = (%x, %q)", emptyClipData, emptyClipMime)
	}
	if seenOverlayTimeout != 25 || !errors.Is(overlayErr, ErrOverlayTimedOut) {
		t.Fatalf("overlay timeoutMs=%v err=%v, want 25 and ErrOverlayTimedOut", seenOverlayTimeout, overlayErr)
	}
}
