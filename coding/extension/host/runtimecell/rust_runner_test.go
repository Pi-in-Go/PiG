package runtimecell

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRustPackedRunnerUsesSDKTransportForLoadFailure(t *testing.T) {
	// Upstream loader.ts awaits each factory and surfaces its failure. A packed member must wake that same host wait using the SDK's platform transport.
	source := renderRustRunner([]RustExtension{{
		Name: "failing-member", Crate: "failing_member", Factory: "new_extension",
	}})
	if strings.Contains(source, "std::os::unix") {
		t.Fatal("generated runner bypasses the SDK transport with a Unix-only API")
	}
	if !strings.Contains(source, "pig_sdk::report_load_failure(&sock)") {
		t.Fatal("generated runner does not report the failed member through its SDK socket")
	}
}

// A failing member's line (`extension "a" load failed: cause`) and the panic output of the next member share one log, and the panic hook writes in
// pieces: the next member must not start until the failing member's line is written and the host's wait for it has ended, as the Go runner's deferred
// built() holds it. Otherwise the pieces interleave and the host, finding no intact line for "a", reads the cause of the member that panicked last.
func TestRustPackedRunnerHoldsTheNextMemberUntilAFailureIsReported(t *testing.T) {
	source := renderRustRunner([]RustExtension{{Name: "a", Crate: "a", Factory: "new_extension"}, {Name: "b", Crate: "b", Factory: "new_extension"}})
	report := strings.Index(source, "pig_sdk::report_load_failure(&sock)")
	release := strings.Index(source, "drop(reported)")
	if report < 0 || release < report {
		t.Fatalf("the failing member's thread releases the next member (drop(reported) at %d) before it reports its failure (at %d)", release, report)
	}
	if !strings.Contains(source, "let reported = built_sender.clone();") {
		t.Fatal("the failing member's thread does not keep the built channel open until it reports")
	}
}

// A Host that was killed took the read end of its extensions' stderr with it. The runner's line about a member that failed, here because a handler ignored the shutdown deadline, then cannot be written. eprintln! panics on that, and the thread died before it counted its member as ended, so the process waited for it forever.
func TestRustPackedRunnerEndsWhenItsHostDiedAndAMemberFails(t *testing.T) {
	rustc, err := exec.LookPath("rustc")
	if err != nil {
		t.Skipf("rustc unavailable: %v", err)
	}
	dir := t.TempDir()
	source := renderRustRunner([]RustExtension{{Name: "a", Crate: "a", Factory: "new_extension"}}) + `
mod pig_sdk { pub fn report_load_failure(_: &str) -> std::io::Result<()> { Ok(()) } }
mod a {
    pub struct Extension;
    pub fn new_extension() -> Extension { Extension }
    impl Extension { pub fn run_with_socket(self, _: &str) -> std::io::Result<()> { Err(std::io::Error::other("extension handlers did not stop before the shutdown deadline")) } }
}
`
	main, binary := filepath.Join(dir, "main.rs"), filepath.Join(dir, "runner.exe")
	if err := os.WriteFile(main, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.CommandContext(t.Context(), rustc, "--edition", "2024", "-o", binary, main).CombinedOutput(); err != nil {
		t.Fatalf("compile the generated runner: %v\n%s", err, out)
	}
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	_ = read.Close()
	defer func() { _ = write.Close() }()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary)
	cmd.Env = append(os.Environ(), "PIG_EXT_SOCKET=gone")
	cmd.Stderr = write
	err = cmd.Run()
	if ctx.Err() != nil {
		t.Fatal("the runner still ran 20s after its host died")
	}
	if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != 1 {
		t.Fatalf("runner ended with %v, want exit status 1", err)
	}
}
