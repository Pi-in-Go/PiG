package control

import "github.com/Pi-in-Go/PiG/chord/next/data"

// RestartRuntime is the narrow server-runtime capability needed by
// RestartSupervised (upstream restart.ts).
type RestartRuntime interface {
	IsSupervised() bool
	Restart()
}

// RestartSupervised restarts the server asynchronously after this turn (so the
// caller's answer goes out before the close ends its link), or refuses with a
// ChordError (`unavailable`) carrying refusal where no supervisor would start
// the server again (upstream restart.ts).
func RestartSupervised(runtime RestartRuntime, refusal string) error {
	return restartSupervisedWith(runtime, refusal, func(fn func()) {
		go fn()
	})
}

func restartSupervisedWith(runtime RestartRuntime, refusal string, schedule func(func())) error {
	if runtime == nil || !runtime.IsSupervised() {
		return data.NewChordError(data.ChordErrorInit{
			Code:    data.CodeUnavailable,
			Message: refusal,
		}, nil)
	}
	schedule(runtime.Restart)
	return nil
}
