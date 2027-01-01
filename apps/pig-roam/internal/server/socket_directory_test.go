// SPDX-License-Identifier: MIT

package server

import (
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/testenv"
)

func TestMain(m *testing.M) {
	testenv.RunWithSocketDir(m)
}
