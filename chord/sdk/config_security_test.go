// SPDX-License-Identifier: MIT

package sdk

import (
	"testing"

	"github.com/Pi-in-Go/PiG/chord/delta"
)

func TestBatchDMalformedPolicyCannotAuthorizeChanges(t *testing.T) {
	for _, v := range []*delta.JsonObject{delta.JsonObjectOf(), delta.JsonObjectOf("generation", float64(1), "gates", []any{delta.JsonObjectOf("kind", "pi.tools.coding")}, "locked", []any{}, "keeps", delta.JsonObjectOf())} {
		if err := DecodePolicySnapshot(v).CheckLocks("pi.tools.coding", "seed", []LockChange{{Field: "disabled", From: true, To: false}}); err == nil {
			t.Errorf("malformed policy authorized edit: %v", v)
		}
	}
}
