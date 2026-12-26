// SPDX-License-Identifier: MIT

package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
	"unicode/utf16"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/files"
)

// colored writes the runs of code as kind:text, plain runs without a kind.
func colored(t *testing.T, code, language string) string {
	t.Helper()
	runs, units := codeRuns(code, language), utf16.Encode([]rune(code))
	var out []string
	for i := 0; i < len(runs); i += 2 {
		text := string(utf16.Decode(units[:runs[i]]))
		if units = units[runs[i]:]; runs[i+1] > 0 {
			text = codeKinds[runs[i+1]-1] + ":" + text
		}
		out = append(out, text)
	}
	if runs != nil && len(units) > 0 {
		t.Fatalf("the runs of %q leave out %q", code, string(utf16.Decode(units)))
	}
	return strings.Join(out, "|")
}

func TestCodeRunsNameTheKindsOfCode(t *testing.T) {
	for _, c := range [][3]string{
		{"go", "// 🐷 <a>&amp;\nreturn \"é\" + 12", "comment:// 🐷 <a>&amp;\n|keyword:return |string:\"é\"| + |number:12"},
		{"json", "{\"a\": true}", "{|variable:\"a\"|: |number:true|}"},
		{"js", "`a ${b} c`", "string:`a |${b}|string: c`"},
		{"nix", "# c\r\nx = 1;", "comment:# c\r\n|variable:x| = |number:1|;"},
		{"no-such-language", "x = 1", ""},
		{"", "x = 1", ""},
		{"go", "a \x01 b", ""},
		{"go", "", ""},
	} {
		if got := colored(t, c[1], c[0]); got != c[2] {
			t.Errorf("%s: %q, want %q", c[0], got, c[2])
		}
	}
	if codeRuns(strings.Repeat("x = 1\n", int(codeColorsLimit/6+1)), "go") != nil {
		t.Error("code over the limit was colored")
	}
}

func TestCodeRunsCoverWholeFiles(t *testing.T) {
	for _, file := range []string{"server.go", "static/index.html", "static/classic.css", "static/classic.js", "../../README.md", "../../Makefile", "../../scripts/check-portmap.py"} {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if colored(t, string(raw), codeLanguage(file)) == "" {
			t.Errorf("%s stayed plain", file)
		}
	}
}

func TestCodeLanguageOfAFile(t *testing.T) {
	got := ""
	for _, p := range []string{"a/b.go", `C:\src\Dockerfile`, "x.TSX", ".env", "LICENSE", "CMakeLists.txt", "a.b/c"} {
		got += fmt.Sprintf("%s ", codeLanguage(p))
	}
	if got != "go dockerfile typescript   cmake  " {
		t.Errorf("languages %q", got)
	}
}

func BenchmarkCodeRuns(b *testing.B) {
	raw, err := os.ReadFile("server.go")
	if err != nil {
		b.Fatal(err)
	}
	b.SetBytes(int64(len(raw)))
	b.ReportAllocs()
	for b.Loop() {
		codeRuns(string(raw), "go")
	}
}

// The longest file Files shows has colors, to its last line. The time limit runs on a clock that stands still while the
// code is colored: this is about length, and how busy the computer is says nothing of it.
func TestTheLongestFileShownIsColored(t *testing.T) {
	synctest.Test(t, theLongestFileShownIsColored)
}

func theLongestFileShownIsColored(t *testing.T) {
	line := "x := \"a\" // b\n"
	code := strings.Repeat(line, int(files.FilesTextMax)/len(line))
	body, err := json.Marshal(map[string]string{"code": code, "file": "a.go"})
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{codeColors: make(chan struct{}, 1)}
	w := httptest.NewRecorder()
	s.handleCodeColors(w, httptest.NewRequest(http.MethodPost, "/api/code/colors", bytes.NewReader(body)))
	var got struct {
		Runs []int `json:"runs"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK {
		t.Fatalf("%d %v", w.Code, err)
	}
	length := 0
	for at := 0; at < len(got.Runs); at += 2 {
		length += got.Runs[at]
	}
	if length != len(code) || got.Runs[len(got.Runs)-1] != 1+slices.Index(codeKinds, "comment") {
		t.Fatalf("colored %d of %d characters", length, len(code))
	}
}

// Code that takes too long stays plain, and holds no page up, also when it takes every place.
func TestSlowCodeStaysPlain(t *testing.T) {
	s := &Server{codeColors: make(chan struct{}, 2)}
	end := make(chan struct{})
	slow := func() []int { <-end; return []int{1, 1} }
	quick := func() []int { return []int{2, 2} }
	for range 3 {
		if got := s.codeRunsWithin(context.Background(), 20*time.Millisecond, slow); got != nil {
			t.Fatalf("slow code: %v", got)
		}
	}
	close(end)
	if got := s.codeRunsWithin(context.Background(), 10*time.Second, quick); len(got) != 2 || got[0] != 2 {
		t.Fatalf("code after the slow one: %v", got)
	}
}

func TestCodeColorsNonOwnerPayloadCapAndIsolation(t *testing.T) {
	sh := newSharing(t)
	guestTok, _ := sh.invited(sh.rt.ThingsWorld().Pi(), "guest", "ColorGuest")

	// 1. Non-owner payload > 128 KiB is rejected with 413, while owner > 128 KiB succeeds.
	bigCode := strings.Repeat("x := 1\n", int(codeColorsSharedLimit/7)+200)
	bigBody, err := json.Marshal(map[string]string{"code": bigCode, "file": "a.go"})
	if err != nil {
		t.Fatal(err)
	}
	guestCode, guestResp := sh.ask(http.MethodPost, "/api/code/colors", guestTok, string(bigBody))
	if guestCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("guest oversized /api/code/colors = %d (%v), want 413", guestCode, guestResp)
	}
	ownerCode, ownerResp := call(t, sh.ts, http.MethodPost, "/api/code/colors", "", string(bigBody))
	if ownerCode != http.StatusOK || ownerResp["runs"] == nil {
		t.Fatalf("owner >128KiB /api/code/colors = %d (%v), want 200 with runs", ownerCode, ownerResp)
	}

	// 2. Saturating the 1-slot non-owner limiter does not starve owner highlighting.
	sh.srv.codeColorsShared <- struct{}{}
	defer func() { <-sh.srv.codeColorsShared }()

	smallBody := `{"code":"return 1","file":"a.go"}`
	reqCtx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(reqCtx, http.MethodPost, sh.ts.URL+"/api/code/colors", strings.NewReader(smallBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+guestTok)
	resp, err := http.DefaultClient.Do(req)
	if err != nil && !strings.Contains(err.Error(), "context deadline exceeded") {
		t.Fatalf("guest request err = %v", err)
	}
	if resp != nil {
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		_ = resp.Body.Close()
		if out["runs"] != nil {
			t.Fatalf("expected guest to receive nil runs when shared slot busy, got %v", out)
		}
	}

	ownerCode, ownerResp = call(t, sh.ts, http.MethodPost, "/api/code/colors", "", smallBody)
	if ownerCode != http.StatusOK || ownerResp["runs"] == nil {
		t.Fatalf("owner starved by guest slot: %d %v", ownerCode, ownerResp)
	}
}
