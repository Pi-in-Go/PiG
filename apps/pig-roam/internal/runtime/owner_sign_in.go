// SPDX-License-Identifier: MIT

package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/signin"
)

// appLabel names the desktop app's sign-in among the owner's.
const appLabel = "PiG Roam app"

func (r *Runtime) listeningOrigin() (string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if u := strings.TrimRight(strings.TrimSpace(r.url), "/"); u != "" {
		return u, true
	}
	return fmt.Sprintf("http://127.0.0.1:%d", r.listening.Port), r.listening.Port > 0
}

// NewOwnerLink makes a link that signs its browser in as the owner: once, within ten minutes. The one before it ends.
func (r *Runtime) NewOwnerLink() (string, error) {
	origin, listens := r.listeningOrigin()
	if r.SignInController() == nil || !listens {
		return "", errors.New("signing in is not possible: " + r.signInProblem())
	}
	return r.SignInOwnerLink().Renew(origin)
}

func (r *Runtime) signInProblem() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.chordError != "" {
		return r.chordError
	}
	return "PiG Roam has not started"
}

// NeedsNode reports whether plugins, and with them the sign-in, did not start because this computer has no Node.js they can
// run on. The words are PiG's (chord/nextnode/plugins discoverNode).
func (r *Runtime) NeedsNode() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return strings.Contains(r.chordError, "evaluating plugins needs Node.js")
}

// SignInApp signs the desktop app in as the owner and gives the token its pages use. The app's port, and with it its
// pages' storage, is new each time it starts, so the sign-in of the run before is of no more use and ends.
func (r *Runtime) SignInApp(ctx context.Context) (string, error) {
	r.mu.Lock()
	signIn := r.signInApp
	r.mu.Unlock()
	if signIn == nil {
		return "", errors.New("signing in is not possible: " + r.signInProblem())
	}
	// The app calls from its main thread, which is locked for its windows. The store's iterators, begun on other threads,
	// must not go on there: the Go runtime ends the program.
	type answer struct {
		token string
		err   error
	}
	done := make(chan answer, 1)
	go func() {
		token, err := signIn(ctx)
		done <- answer{token, err}
	}()
	a := <-done
	return a.token, a.err
}

func signInApp(ctx context.Context, ownerFn signin.MachineOwnerProvider, flow *signin.FlowClient, signIns *signin.SignInsClient) (string, error) {
	issued, err := signin.SignInOwner(ctx, ownerFn, flow, appLabel, signin.KindDevice)
	if err != nil {
		return "", err
	}
	owner, _, err := ownerFn(ctx)
	if err != nil {
		return "", err
	}
	for after := ""; ; {
		rows, next, err := signIns.RowsOfIdentity(ctx, signin.OwnerProvider, owner, 100, after)
		if err != nil {
			return "", err
		}
		for _, row := range rows {
			if row.Label == appLabel && row.SignIn != issued.SignIn {
				if _, err := signIns.Revoke(ctx, owner, row.SignIn); err != nil {
					return "", err
				}
			}
		}
		if next == "" {
			return issued.Token, nil
		}
		after = next
	}
}
