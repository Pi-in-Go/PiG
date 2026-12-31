package sessions

import (
	"bufio"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/next/data"
)

type mayAskKey struct {
	role     string
	cPerson  string
	cSession string
	tCaller  string
	tSession string
}

type fenceKey struct {
	sameInc    bool
	rowSeq     int64
	reportKind string
	reportSeq  int64
	current    bool
}

func TestMayAskMatchesExportedTLATableExhaustively(t *testing.T) {
	tablePath := filepath.Join("..", "..", "proof", "tla", "tables", "model_tables.txt")
	f, err := os.Open(tablePath)
	if err != nil {
		t.Fatalf("open exported TLA+ table %s: %v", tablePath, err)
	}
	defer f.Close()

	roles := []string{"SERVER", "PERSON", "WORKER"}
	persons := []string{"none", "p1", "p2"}
	sessIDs := []string{"none", "s1", "s2"}

	want := make(map[mayAskKey]bool, 243)
	rowCount := 0
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "MAYASK|") {
			continue
		}
		rowCount++
		parts := strings.Split(line, "|")
		if len(parts) != 7 {
			t.Fatalf("malformed MAYASK row %q", line)
		}
		role, cPerson, cSession, tCaller, tSession := parts[1], parts[2], parts[3], parts[4], parts[5]
		if !slices.Contains(roles, role) {
			t.Fatalf("invalid role token %q in row %q", role, line)
		}
		if !slices.Contains(persons, cPerson) {
			t.Fatalf("invalid caller person token %q in row %q", cPerson, line)
		}
		if !slices.Contains(sessIDs, cSession) {
			t.Fatalf("invalid caller session token %q in row %q", cSession, line)
		}
		if !slices.Contains(persons, tCaller) {
			t.Fatalf("invalid target caller token %q in row %q", tCaller, line)
		}
		if !slices.Contains(sessIDs, tSession) {
			t.Fatalf("invalid target session token %q in row %q", tSession, line)
		}
		wantAllowed := mustParseStrictBool(t, parts[6], line)

		key := mayAskKey{
			role:     role,
			cPerson:  cPerson,
			cSession: cSession,
			tCaller:  tCaller,
			tSession: tSession,
		}
		if _, dup := want[key]; dup {
			t.Fatalf("duplicate MAYASK row for input %+v (line %q)", key, line)
		}
		want[key] = wantAllowed
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("scan %s: %v", tablePath, err)
	}

	checked := 0
	for _, role := range roles {
		for _, cPerson := range persons {
			for _, cSession := range sessIDs {
				for _, tCaller := range persons {
					for _, tSession := range sessIDs {
						key := mayAskKey{
							role:     role,
							cPerson:  cPerson,
							cSession: cSession,
							tCaller:  tCaller,
							tSession: tSession,
						}
						wantAllowed, ok := want[key]
						if !ok {
							t.Fatalf("missing TLA+ MAYASK row for input %+v", key)
						}

						var principal data.Principal
						switch role {
						case "SERVER":
							principal = base.ServerPrincipalValue
						case "PERSON":
							if cPerson == "none" {
								principal = base.PersonPrincipal("", "", "")
							} else {
								principal = base.PersonPrincipal(base.PersonId(cPerson), cPerson, "signin-1")
							}
						case "WORKER":
							if cSession == "none" {
								principal = base.WorkerPrincipal("")
							} else {
								principal = base.WorkerPrincipal(base.SessionId(cSession))
							}
						}

						var targetKey base.CallerKey
						if tCaller != "none" {
							targetKey = base.CallerKeyOf(base.PersonPrincipal(base.PersonId(tCaller), tCaller, "signin-t"))
						}
						var targetSess SessionID
						if tSession != "none" {
							targetSess = SessionID(tSession)
						}

						gotErr := MayAsk(principal, targetSess, targetKey)
						gotAllowed := gotErr == nil
						if gotAllowed != wantAllowed {
							t.Fatalf("MayAsk drift from RemoteLoopbackPrivilege.tla for %+v: Go allowed=%v (err=%v), TLA+=%v",
								key, gotAllowed, gotErr, wantAllowed)
						}
						checked++
					}
				}
			}
		}
	}
	if rowCount != len(want) {
		t.Fatalf("parsed %d MAYASK rows but recorded %d unique inputs", rowCount, len(want))
	}
	if checked != len(want) {
		t.Fatalf("checked %d MAYASK combinations, but TLA+ table has %d unique rows", checked, len(want))
	}
	if checked != 243 {
		t.Fatalf("expected 243 MAYASK combinations checked, got %d", checked)
	}
}

func TestFenceMatchesExportedTLATableExhaustively(t *testing.T) {
	tablePath := filepath.Join("..", "..", "proof", "tla", "tables", "model_tables.txt")
	f, err := os.Open(tablePath)
	if err != nil {
		t.Fatalf("open exported TLA+ table %s: %v", tablePath, err)
	}
	defer f.Close()

	bools := []bool{false, true}
	rowSeqs := []int64{0, 1, 2}
	reportKinds := []string{"whole", "changes"}
	reportSeqs := []int64{0, 1, 2, 3}
	validDecisions := []FenceDecision{FenceApply, FenceSendWhole, FenceBehind, FenceStale}

	want := make(map[fenceKey]FenceDecision, 96)
	rowCount := 0
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "FENCE|") {
			continue
		}
		rowCount++
		parts := strings.Split(line, "|")
		if len(parts) != 7 {
			t.Fatalf("malformed FENCE row %q", line)
		}
		sameInc := mustParseStrictBool(t, parts[1], line)
		rowSeq := mustParseSeq(t, parts[2], 2, line)
		reportKind := parts[3]
		if !slices.Contains(reportKinds, reportKind) {
			t.Fatalf("invalid reportKind token %q in row %q", reportKind, line)
		}
		reportSeq := mustParseSeq(t, parts[4], 3, line)
		current := mustParseStrictBool(t, parts[5], line)
		decision := FenceDecision(parts[6])
		if !slices.Contains(validDecisions, decision) {
			t.Fatalf("invalid FenceDecision token %q in row %q", parts[6], line)
		}

		key := fenceKey{
			sameInc:    sameInc,
			rowSeq:     rowSeq,
			reportKind: reportKind,
			reportSeq:  reportSeq,
			current:    current,
		}
		if _, dup := want[key]; dup {
			t.Fatalf("duplicate FENCE row for input %+v (line %q)", key, line)
		}
		want[key] = decision
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("scan %s: %v", tablePath, err)
	}

	checked := 0
	for _, sameInc := range bools {
		for _, rowSeq := range rowSeqs {
			for _, reportKind := range reportKinds {
				for _, reportSeq := range reportSeqs {
					for _, current := range bools {
						key := fenceKey{
							sameInc:    sameInc,
							rowSeq:     rowSeq,
							reportKind: reportKind,
							reportSeq:  reportSeq,
							current:    current,
						}
						expected, ok := want[key]
						if !ok {
							t.Fatalf("missing TLA+ FENCE row for input %+v", key)
						}

						rowInc := "inc-a"
						repInc := "inc-b"
						if sameInc {
							repInc = rowInc
						}
						got := Fence(rowInc, rowSeq, repInc, reportKind, reportSeq, current)
						if got != expected {
							t.Fatalf("Fence drift from ChordSyncApplyOrdering.tla for %+v: Go=%q, TLA+=%q", key, got, expected)
						}
						checked++
					}
				}
			}
		}
	}
	if rowCount != len(want) {
		t.Fatalf("parsed %d FENCE rows but recorded %d unique inputs", rowCount, len(want))
	}
	if checked != len(want) {
		t.Fatalf("checked %d FENCE combinations, but TLA+ table has %d unique rows", checked, len(want))
	}
	if checked != 96 {
		t.Fatalf("expected 96 FENCE combinations checked, got %d", checked)
	}
}

func mustParseStrictBool(t *testing.T, s, line string) bool {
	t.Helper()
	switch s {
	case "true":
		return true
	case "false":
		return false
	default:
		t.Fatalf("invalid bool token %q in row %q (want \"true\" or \"false\")", s, line)
		return false
	}
}

func mustParseSeq(t *testing.T, s string, max int64, line string) int64 {
	t.Helper()
	switch s {
	case "0":
		return 0
	case "1":
		if max >= 1 {
			return 1
		}
	case "2":
		if max >= 2 {
			return 2
		}
	case "3":
		if max >= 3 {
			return 3
		}
	}
	t.Fatalf("invalid seq token %q in row %q (want 0..%d)", s, line, max)
	return 0
}
