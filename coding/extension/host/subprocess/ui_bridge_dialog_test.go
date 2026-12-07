// SPDX-License-Identifier: MIT

package subprocess

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/MichaelKinsy/PiG/coding/extension"
)

type stubDialogUI struct {
	extension.UIContext
	gotReq extension.ModalDialogRequest
	resp   extension.ModalDialogResponse
}

func (s *stubDialogUI) ShowDialog(_ context.Context, req extension.ModalDialogRequest) (extension.ModalDialogResponse, error) {
	s.gotReq = req
	return s.resp, nil
}

func TestUIBridgeShowDialogRoundTripAndNoopFallback(t *testing.T) {
	reqRaw, _ := json.Marshal(extension.ModalDialogRequest{
		Title:    "Help",
		Lines:    []string{"ctrl+p  palette", "esc     close"},
		Backdrop: "dim",
	})

	// Headless / NoopUIContext returns Dismissed=false cleanly.
	b := NewUIBridge(nil)
	res, err := b.HandleCall("ext", &CallPayload{Method: CallUIShowDialog, Args: reqRaw})
	if err != nil {
		t.Fatalf("noop showDialog: %v", err)
	}
	var got extension.ModalDialogResponse
	if err := json.Unmarshal(res.Result, &got); err != nil || got.Dismissed {
		t.Fatalf("noop showDialog = %s, err=%v", res.Result, err)
	}

	// Bound ModalDialogUI receives request and returns Dismissed=true.
	ui := &stubDialogUI{
		UIContext: extension.NoopUIContext,
		resp:      extension.ModalDialogResponse{Dismissed: true},
	}
	b.SetUIContext(ui)
	res, err = b.HandleCall("ext", &CallPayload{Method: CallUIShowDialog, Args: reqRaw})
	if err != nil {
		t.Fatalf("bound showDialog: %v", err)
	}
	if ui.gotReq.Title != "Help" || ui.gotReq.Backdrop != "dim" || len(ui.gotReq.Lines) != 2 {
		t.Fatalf("ui.gotReq = %+v", ui.gotReq)
	}
	if err := json.Unmarshal(res.Result, &got); err != nil || !got.Dismissed {
		t.Fatalf("bound showDialog = %s, err=%v", res.Result, err)
	}
}
