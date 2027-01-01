package admission

import (
	"bufio"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestDecideMatchesExportedTLATableExhaustively(t *testing.T) {
	tablePath := filepath.Join("..", "..", "..", "proof", "tla", "tables", "model_tables.txt")
	f, err := os.Open(tablePath)
	if err != nil {
		t.Fatalf("open exported TLA+ table %s: %v", tablePath, err)
	}
	defer f.Close()

	want := make(map[Input]bool, 2304)
	rowCount := 0
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "ADMIT|") {
			continue
		}
		rowCount++
		parts := strings.Split(line, "|")
		if len(parts) != 10 {
			t.Fatalf("malformed ADMIT row %q", line)
		}
		origin := mustParseOrigin(t, parts[1], line)
		action := mustParseAction(t, parts[2], line)
		auth := mustParseAuthLevel(t, parts[5], line)
		in := Input{
			Origin:                    origin,
			Action:                    action,
			AllowRemote:               mustParseBool(t, parts[3]),
			AllowRemoteTerminal:       mustParseBool(t, parts[4]),
			Auth:                      auth,
			TrustedCaller:             mustParseBool(t, parts[6]),
			HostMatchesLoopbackOrBind: mustParseBool(t, parts[7]),
			FolderWithinOpened:        mustParseBool(t, parts[8]),
		}
		if _, dup := want[in]; dup {
			t.Fatalf("duplicate ADMIT row for input %+v (line %q)", in, line)
		}
		want[in] = mustParseBool(t, parts[9])
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("scan %s: %v", tablePath, err)
	}

	bools := []bool{false, true}
	checked := 0
	for _, o := range AllOrigins {
		for _, act := range AllActions {
			for _, ar := range bools {
				for _, art := range bools {
					for _, al := range AllAuthLevels {
						for _, tc := range bools {
							for _, hk := range bools {
								for _, fk := range bools {
									in := Input{
										Origin:                    o,
										Action:                    act,
										AllowRemote:               ar,
										AllowRemoteTerminal:       art,
										Auth:                      al,
										TrustedCaller:             tc,
										HostMatchesLoopbackOrBind: hk,
										FolderWithinOpened:        fk,
									}
									expected, ok := want[in]
									if !ok {
										t.Fatalf("missing TLA+ table row for input %+v", in)
									}
									got := Decide(in)
									if got.Allowed != expected {
										t.Fatalf("drift from RemoteLoopbackPrivilege.tla for %+v: Go Decide=%v (reason=%s), TLA+=%v", in, got.Allowed, got.Reason, expected)
									}
									checked++
								}
							}
						}
					}
				}
			}
		}
	}
	if rowCount != len(want) {
		t.Fatalf("parsed %d ADMIT rows but recorded %d unique inputs", rowCount, len(want))
	}
	if checked != len(want) {
		t.Fatalf("checked %d combinations, but TLA+ table has %d unique ADMIT rows", checked, len(want))
	}
	if checked != 2304 {
		t.Fatalf("expected 2304 exhaustive ADMIT combinations, checked %d", checked)
	}
}

func TestClassifyOriginExhaustive(t *testing.T) {
	cases := []struct {
		empty    bool
		loopback bool
		want     Origin
		local    bool
	}{
		{true, false, OriginInProcess, true},
		{true, true, OriginInProcess, true},
		{false, true, OriginLoopback, true},
		{false, false, OriginRemote, false},
	}
	for _, tc := range cases {
		got := ClassifyOrigin(tc.empty, tc.loopback)
		if got != tc.want {
			t.Fatalf("ClassifyOrigin(%v, %v) = %q, want %q", tc.empty, tc.loopback, got, tc.want)
		}
		if IsLocalOrigin(got) != tc.local {
			t.Fatalf("IsLocalOrigin(%q) = %v, want %v", got, IsLocalOrigin(got), tc.local)
		}
	}
}

func mustParseOrigin(t *testing.T, s, line string) Origin {
	t.Helper()
	o := Origin(s)
	if !slices.Contains(AllOrigins, o) {
		t.Fatalf("invalid Origin token %q in row %q", s, line)
	}
	return o
}

func mustParseAction(t *testing.T, s, line string) Action {
	t.Helper()
	a := Action(s)
	if !slices.Contains(AllActions, a) {
		t.Fatalf("invalid Action token %q in row %q", s, line)
	}
	return a
}

func mustParseAuthLevel(t *testing.T, s, line string) AuthLevel {
	t.Helper()
	al := AuthLevel(s)
	if !slices.Contains(AllAuthLevels, al) {
		t.Fatalf("invalid AuthLevel token %q in row %q", s, line)
	}
	return al
}

func mustParseBool(t *testing.T, s string) bool {
	t.Helper()
	switch s {
	case "true":
		return true
	case "false":
		return false
	default:
		t.Fatalf("invalid bool token %q (want \"true\" or \"false\")", s)
		return false
	}
}
