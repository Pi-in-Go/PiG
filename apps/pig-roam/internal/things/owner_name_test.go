// SPDX-License-Identifier: MIT

package things

import (
	"path/filepath"
	"testing"
)

// The owner is named after the account at the first start (upstream people.ts ensureOwner). A store
// holding the placeholder takes the name later; a name somebody chose stays.
func TestOwnerIsNamedAfterTheAccount(t *testing.T) {
	path := filepath.Join(t.TempDir(), "things.sqlite")
	open := func(user string, rename string) string {
		t.Helper()
		w, err := OpenWorld(path, StoreConfig{MachineUser: user})
		if err != nil {
			t.Fatal(err)
		}
		defer w.Close()
		me := PersonCaller(w.MachineOwner())
		if rename != "" {
			if err := w.RenamePerson(me, w.MachineOwner(), rename); err != nil {
				t.Fatal(err)
			}
		}
		info, err := w.Me(me)
		if err != nil {
			t.Fatal(err)
		}
		return info.Name
	}
	for _, step := range []struct{ user, rename, want string }{
		{"", "", "Owner"},
		{"élodie", "", "Élodie"},
		{"sam", "", "Élodie"},
		{"sam", "Ada Lovelace", "Ada Lovelace"},
		{"sam", "", "Ada Lovelace"},
	} {
		if got := open(step.user, step.rename); got != step.want {
			t.Fatalf("owner for account %q renamed %q = %q, want %q", step.user, step.rename, got, step.want)
		}
	}
}
