package environments

import (
	"errors"
	"os"
	"strings"
	"time"
)

// nodeProcessDrainDelay is how long output is drained after the program exits
// (reset on each chunk) before letting go of pipes held open by detached descendants.
// Upstream: apps/p4/plugins/environments/node-process.ts (`DRAIN_MS`).
const nodeProcessDrainDelay = 100 * time.Millisecond

type processEnding int

const (
	endingNone processEnding = iota
	endingClosed
	endingLost
)

var (
	errWindowsProcessNeedsDaemon = errors.New("environments: a program on This device needs pi-env's daemon on Windows")
	errProcessesClosed           = errors.New("environments: This device's programs were closed")
	errEmptyArgv                 = errors.New("environments: no program to start (empty argv)")
	errProgramClosed             = errors.New("environments: the program was closed")
	errProgramLost               = errors.New("environments: the program was lost with its machine's programs")
)

// mergeProcessEnv returns os.Environ() overlaid with extra (extra wins on matching keys).
func mergeProcessEnv(extra map[string]string) []string {
	base := os.Environ()
	if len(extra) == 0 {
		return base
	}
	out := make([]string, 0, len(base)+len(extra))
	index := make(map[string]int, len(base))
	for _, entry := range base {
		if k, _, ok := strings.Cut(entry, "="); ok {
			index[k] = len(out)
		}
		out = append(out, entry)
	}
	for k, v := range extra {
		kv := k + "=" + v
		if idx, ok := index[k]; ok {
			out[idx] = kv
		} else {
			index[k] = len(out)
			out = append(out, kv)
		}
	}
	return out
}
