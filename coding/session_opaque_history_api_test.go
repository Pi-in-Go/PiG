// SPDX-License-Identifier: MIT

package coding_test

import (
	"reflect"
	"testing"

	"github.com/Pi-in-Go/PiG/coding"
)

func TestSessionManagerDoesNotExposeOpaqueHistoryHelpers(t *testing.T) {
	typ := reflect.TypeOf((*coding.SessionManager)(nil))
	for _, name := range []string{"ContextSettingsBranch", "BuildSessionContextProjectionView"} {
		if _, ok := typ.MethodByName(name); ok {
			t.Errorf("SessionManager unexpectedly exports %s", name)
		}
	}
}
