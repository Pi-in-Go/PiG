// SPDX-License-Identifier: MIT

package runtime

import (
	"context"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/signin"
)

// A start whose pages are not built in time, as on a computer with much else to do, still signs people in.
func TestAStartThatWaitsNoLongerForItsPagesSignsIn(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	rt, err := Start(ctx, Options{IsolatedRoot: t.TempDir(), CWD: t.TempDir(), basesWithin: time.Nanosecond})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rt.Close(context.Background()) })
	for _, name := range []string{signin.OwnerProvider, signin.InviteProvider} {
		if _, there := rt.SignInProviders().Get(name); !there {
			t.Errorf("no sign-in of the kind %q", name)
		}
	}
	if token, err := rt.SignInApp(ctx); err != nil || token == "" {
		t.Errorf("the owner signs in: %v", err)
	}
}
