// SPDX-License-Identifier: MIT

package things

import (
	"testing"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// A page's plugin holds an object by name, version and fingerprint, so these are upstream's own (v1.10.0).
func TestMeUnderUpstreamsNameIsUpstreamsContract(t *testing.T) {
	c, err := contracts.Remote(PiContractMe, meDeclaration())
	if err != nil {
		t.Fatal(err)
	}
	if c.Version != 1 || c.Fingerprint != "404e897228152d39" {
		t.Errorf("version %d, fingerprint %s; upstream has 1, 404e897228152d39", c.Version, c.Fingerprint)
	}
}
