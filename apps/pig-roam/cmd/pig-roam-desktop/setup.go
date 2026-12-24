//go:build !ios && !android

// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"os"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/setup"
	"github.com/egoist/mygo"
)

// setupCover is the kind of cover that has no page behind it to reload.
const setupCover = "setup"

// missingParts names what PiG Roam needs and this computer lacks, and where it comes from.
func missingParts(node, agent bool) []string {
	var out []string
	if node {
		out = append(out, "Node.js, which runs its plugins and sign-in, from nodejs.org")
	}
	if agent {
		out = append(out, "the pig agent, which answers in its sessions, from pi-in-go.dev")
	}
	return out
}

// offerSetup asks before it fetches anything. Set up, the app starts again; otherwise carryOn opens it as it is. It must
// not run on the main thread, which its dialogs need.
func offerSetup(missing []string, carryOn func()) {
	answer, err := mygo.Dialog.Message(mygo.MessageOptions{
		Type:         mygo.MessageQuestion,
		Title:        windowTitle,
		Message:      "Finish setting up PiG Roam?",
		Detail:       "This computer does not have:\n\n• " + strings.Join(missing, "\n• ") + "\n\nPiG Roam can download and install it for you, in your home folder.",
		Buttons:      []string{"Set Up", "Not Now"},
		CancelButton: 1,
	})
	if err != nil || answer.Button != 0 {
		mygo.App.WhenReady(carryOn)
		return
	}
	shown := make(chan *mygo.Window, 1)
	mygo.App.WhenReady(func() {
		shown <- mygo.NewWindow(mygo.WindowOptions{
			Title: windowTitle, URL: "about:blank", Width: 520, Height: 240, DisableResize: true,
			BackgroundColor: "light-dark(#f8f8f8, #101c1a)",
		})
	})
	win := <-shown
	say := func(line string) {
		win.Page().LoadHTML(buildDesktopCoverHTML(setupCover, "Setting up PiG Roam", line+"…", ""), "about:blank")
	}
	_, err = setup.Node(context.Background(), say)
	if err == nil && !setup.HasAgent() {
		err = setup.Agent(context.Background(), say, os.Stderr)
	}
	if err != nil {
		_, _ = mygo.Dialog.Message(mygo.MessageOptions{
			Type: mygo.MessageError, Title: windowTitle, Message: "PiG Roam could not finish setting up", Detail: err.Error(),
		})
		mygo.App.WhenReady(func() {
			carryOn() // first: on Linux and Windows the app ends with its last window
			win.Destroy()
		})
		return
	}
	mygo.App.Relaunch()
}
