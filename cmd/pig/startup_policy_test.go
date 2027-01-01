package main

import (
	"bytes"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/internal/procpolicy"
)

// earlyPolicyChildEnv makes the test binary run the child branch below: after this package's initialization it reports the
// GOMAXPROCS and GC percent in force at test entry and the number of collections package initialization already ran.
const earlyPolicyChildEnv = "PIG_TEST_EARLY_POLICY_CHILD"

func TestEarlyStartupPolicy(t *testing.T) {
	if os.Getenv(earlyPolicyChildEnv) == "1" {
		width := runtime.GOMAXPROCS(0)
		gogc := debug.SetGCPercent(-1)
		debug.SetGCPercent(gogc)
		var stats runtime.MemStats
		runtime.ReadMemStats(&stats)
		t.Logf("early-policy width=%d gogc=%d numgc=%d", width, gogc, stats.NumGC)
		return
	}
	if testing.Short() {
		t.Skip("runs the cmd/pig test binary in a child process")
	}

	// The runtime default before the policy applies, without changing this test binary's width for other tests.
	before := runtime.GOMAXPROCS(0)
	runtime.SetDefaultGOMAXPROCS()
	defaultWidth := runtime.GOMAXPROCS(0)
	runtime.GOMAXPROCS(before)

	var environment []string
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		switch name {
		case "GOMAXPROCS", "GOGC", "GOMEMLIMIT", "GODEBUG":
			continue
		}
		environment = append(environment, entry)
	}
	child := func(t *testing.T, extra ...string) (width, gogc, numgc int, gcLine string) {
		t.Helper()
		command := exec.Command(os.Args[0], "-test.run=^TestEarlyStartupPolicy$", "-test.v")
		command.Env = append(append(append([]string(nil), environment...), earlyPolicyChildEnv+"=1", "GODEBUG=gctrace=1"), extra...)
		var stdout, stderr bytes.Buffer
		command.Stdout, command.Stderr = &stdout, &stderr
		if err := command.Run(); err != nil {
			t.Fatalf("child: %v\n%s%s", err, stdout.String(), stderr.String())
		}
		m := regexp.MustCompile(`early-policy width=(\d+) gogc=(-?\d+) numgc=(\d+)`).FindStringSubmatch(stdout.String())
		if m == nil {
			t.Fatalf("child printed no early-policy line:\n%s", stdout.String())
		}
		width, _ = strconv.Atoi(m[1])
		gogc, _ = strconv.Atoi(m[2])
		numgc, _ = strconv.Atoi(m[3])
		if loc := regexp.MustCompile(`(?m)^gc 1 .* (\d+) P$`).FindStringSubmatch(stderr.String()); loc != nil {
			gcLine = loc[1]
		}
		return width, gogc, numgc, gcLine
	}

	t.Run("unset", func(t *testing.T) {
		width, gogc, numgc, firstGCPs := child(t)
		want := min(procpolicy.Cap, defaultWidth)
		if width != want {
			t.Errorf("at test entry GOMAXPROCS = %d, want %d (runtime default %d): pigstart did not apply before package initialization finished", width, want, defaultWidth)
		}
		if gogc != 100 {
			t.Errorf("at test entry GOGC = %d, want 100 with GOGC unset", gogc)
		}
		if firstGCPs != "" {
			if n, err := strconv.Atoi(firstGCPs); err != nil || n > want {
				t.Errorf("the first collection ran with %s Ps, want at most %d (numgc at entry %d)", firstGCPs, want, numgc)
			}
		} else {
			t.Logf("no collection ran during package initialization on this host (runtime default %d Ps, numgc at entry %d)", defaultWidth, numgc)
		}
	})
	t.Run("user environment wins", func(t *testing.T) {
		width, gogc, _, _ := child(t, "GOMAXPROCS=7", "GOGC=400")
		if width != 7 || gogc != 400 {
			t.Errorf("GOMAXPROCS=7 GOGC=400: at entry width %d, GOGC %d; want 7, 400", width, gogc)
		}
	})
}

// TestEarlyPolicyImportOrder keeps the startup package imported by cmd/pig before its other PiG imports, so a formatter or
// import sorter that merges the groups cannot move it behind a package whose initialization allocates.
func TestEarlyPolicyImportOrder(t *testing.T) {
	source, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	file, err := parser.ParseFile(token.NewFileSet(), "main.go", source, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	const want = "github.com/Pi-in-Go/PiG/internal/pigstart"
	pigstartPos := token.NoPos
	otherPos := token.NoPos
	otherPath := ""
	for _, spec := range file.Imports {
		path, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			t.Fatal(err)
		}
		if path == want {
			if spec.Name == nil || spec.Name.Name != "_" {
				t.Errorf("%s should be a blank import", want)
			}
			pigstartPos = spec.Pos()
			continue
		}
		if strings.HasPrefix(path, "github.com/Pi-in-Go/PiG/") && otherPos == token.NoPos {
			otherPos, otherPath = spec.Pos(), path
		}
	}
	if pigstartPos == token.NoPos {
		t.Fatalf("cmd/pig/main.go does not import %s", want)
	}
	if otherPos != token.NoPos && pigstartPos >= otherPos {
		t.Errorf("%s appears after %s; it must stay first so an import sorter cannot move it behind package initialization", want, otherPath)
	}
}
