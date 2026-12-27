package base

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Ports apps/p4/test/apply-records.test.ts
func TestApplyRecords(t *testing.T) {
	newRecord := func(seq int) ApplyRecord {
		return ApplyRecord{
			Seq:           seq,
			AppliedAt:     EpochMs(seq),
			Steps:         []ApplyStepRecord{},
			Stopped:       nil,
			RestartNeeded: []string{},
			Comparison:    BaseComparison{Kind: "compared"},
		}
	}

	t.Run("holds none before first apply and numbers first 1", func(t *testing.T) {
		dir := t.TempDir()
		var reported []error
		recs, err := OpenApplyRecords(dir, func(e error) { reported = append(reported, e) })
		if err != nil {
			t.Fatal(err)
		}
		if recs.Followed.Value() != nil {
			t.Fatalf("expected nil before first apply, got %+v", recs.Followed.Value())
		}
		if got := recs.Next(); got != 1 {
			t.Fatalf("expected next=1, got %d", got)
		}
		if len(reported) != 0 {
			t.Fatalf("expected no errors reported, got %v", reported)
		}
	})

	t.Run("notifies followers immediately, persists atomically, and continues seq across reopen", func(t *testing.T) {
		dir := t.TempDir()
		var reported []error
		recs, err := OpenApplyRecords(dir, func(e error) { reported = append(reported, e) })
		if err != nil {
			t.Fatal(err)
		}
		var seen []*ApplyRecord
		_, detach := recs.Followed.Attach(func(v *ApplyRecord) { seen = append(seen, v) })
		defer detach()

		rec := newRecord(recs.Next())
		recs.Record(rec)
		if len(seen) != 1 || seen[0] == nil || seen[0].Seq != 1 {
			t.Fatalf("expected immediate follower notification, got %+v", seen)
		}
		recs.Written()

		raw, err := os.ReadFile(filepath.Join(dir, "server", "last-apply.json"))
		if err != nil {
			t.Fatalf("read last-apply.json: %v", err)
		}
		var onDisk ApplyRecord
		if err := json.Unmarshal(raw, &onDisk); err != nil {
			t.Fatalf("unmarshal last-apply.json: %v", err)
		}
		if onDisk.Seq != 1 || onDisk.Comparison.Kind != "compared" {
			t.Fatalf("unexpected on-disk record: %+v", onDisk)
		}

		again, err := OpenApplyRecords(dir, func(e error) { reported = append(reported, e) })
		if err != nil {
			t.Fatal(err)
		}
		if again.Followed.Value() == nil || again.Followed.Value().Seq != 1 {
			t.Fatalf("expected reopened record seq=1, got %+v", again.Followed.Value())
		}
		if got := again.Next(); got != 2 {
			t.Fatalf("expected reopened next=2, got %d", got)
		}
		if len(reported) != 0 {
			t.Fatalf("unexpected reported errors: %v", reported)
		}
	})

	t.Run("keeps newest record when two are recorded back-to-back", func(t *testing.T) {
		dir := t.TempDir()
		recs, err := OpenApplyRecords(dir, nil)
		if err != nil {
			t.Fatal(err)
		}
		recs.Record(newRecord(recs.Next()))
		newer := newRecord(recs.Next())
		recs.Record(newer)
		recs.Written()

		raw, err := os.ReadFile(filepath.Join(dir, "server", "last-apply.json"))
		if err != nil {
			t.Fatal(err)
		}
		var onDisk ApplyRecord
		if err := json.Unmarshal(raw, &onDisk); err != nil {
			t.Fatal(err)
		}
		if onDisk.Seq != newer.Seq {
			t.Fatalf("expected newest seq %d on disk, got %d", newer.Seq, onDisk.Seq)
		}
	})

	t.Run("reads invalid or corrupt file as nil and reports it", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "server"), 0o700); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dir, "server", "last-apply.json")
		var reported []error
		report := func(e error) { reported = append(reported, e) }

		_ = os.WriteFile(file, []byte(`{"seq":"one"}`), 0o600)
		r1, _ := OpenApplyRecords(dir, report)
		if r1.Followed.Value() != nil || len(reported) != 1 {
			t.Fatalf("expected nil + 1 error for invalid schema, got val=%v errs=%v", r1.Followed.Value(), reported)
		}

		_ = os.WriteFile(file, []byte(`{`), 0o600)
		r2, _ := OpenApplyRecords(dir, report)
		if r2.Followed.Value() != nil || len(reported) != 2 {
			t.Fatalf("expected nil + 2 errors for corrupt JSON, got val=%v errs=%v", r2.Followed.Value(), reported)
		}
	})

	t.Run("Close drains in-flight writes and ignores subsequent Record calls", func(t *testing.T) {
		dir := t.TempDir()
		recs, err := OpenApplyRecords(dir, nil)
		if err != nil {
			t.Fatal(err)
		}
		recs.Record(newRecord(recs.Next()))
		recs.Close()
		if err := os.RemoveAll(filepath.Join(dir, "server")); err != nil {
			t.Fatal(err)
		}
		recs.Record(newRecord(recs.Next()))
		if _, err := os.Stat(filepath.Join(dir, "server")); !os.IsNotExist(err) {
			t.Fatalf("expected no writes after Close, got stat err = %v", err)
		}
	})
}

// Ports apps/p4/test/files.test.ts
func TestFilesPrivacyAndConfig(t *testing.T) {
	home := shortTempDir(t, "p4-home-")
	realHome, err := filepath.EvalSymlinks(home)
	if err == nil {
		home = realHome
	}
	t.Setenv("HOME", home)
	t.Setenv("PIG_ROAM_HOME", "")

	t.Run("PisRoot defaults to ~/.pig-roam and honors PIG_ROAM_HOME without touching ~/.pi/p4", func(t *testing.T) {
		got, err := PisRoot()
		if err != nil {
			t.Fatal(err)
		}
		want := filepath.Join(home, ".pig-roam")
		if got != want {
			t.Fatalf("PisRoot() = %q, want %q", got, want)
		}
		if _, err := os.Stat(filepath.Join(home, ".pi", "p4")); !os.IsNotExist(err) {
			t.Fatalf("expected ~/.pi/p4 to stay absent, stat err = %v", err)
		}

		custom := filepath.Join(home, "custom-pig-roam-home")
		t.Setenv("PIG_ROAM_HOME", custom)
		gotCustom, err := PisRoot()
		if err != nil {
			t.Fatal(err)
		}
		if gotCustom != custom {
			t.Fatalf("PisRoot() with PIG_ROAM_HOME = %q, want %q", gotCustom, custom)
		}
		for _, reserved := range []string{"prompts", "skills", "uploads", "imports"} {
			if err := os.MkdirAll(filepath.Join(custom, reserved), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := OpenDataDir(filepath.Join(custom, "default")); err != nil {
			t.Fatal(err)
		}
		gotPis, err := Pis()
		if err != nil {
			t.Fatal(err)
		}
		if len(gotPis) != 1 || gotPis[0].Name != "default" {
			t.Fatalf("Pis() included reserved dir or missed default: %+v", gotPis)
		}
		t.Setenv("PIG_ROAM_HOME", "")
	})

	t.Run("isPiName validates kebab/snake lowercase <=32 chars", func(t *testing.T) {
		for _, good := range []string{"a", "work", "pi-2", "my_pi", "0", strings.Repeat("a", 32)} {
			if !IsPiName(good) {
				t.Errorf("expected IsPiName(%q) = true", good)
			}
		}
		for _, bad := range []string{"", "A", "a b", "../x", "a/b", ".", "-a", "_a", strings.Repeat("a", 33), "ä"} {
			if IsPiName(bad) {
				t.Errorf("expected IsPiName(%q) = false", bad)
			}
		}
	})

	t.Run("keptPort returns 8799 for default Pi, 0 for named Pi, and persists via keepPort", func(t *testing.T) {
		defRaw, err := DataDirOf(PiChoice{})
		if err != nil {
			t.Fatal(err)
		}
		defDir, err := OpenDataDir(defRaw)
		if err != nil {
			t.Fatal(err)
		}
		workRaw, err := DataDirOf(PiChoice{Pi: "work"})
		if err != nil {
			t.Fatal(err)
		}
		workDir, err := OpenDataDir(workRaw)
		if err != nil {
			t.Fatal(err)
		}
		p, kept, err := KeptPort(defDir)
		if err != nil || p != DefaultPort || kept {
			t.Fatalf("default KeptPort = (%d, %v, %v), want (8799, false, nil)", p, kept, err)
		}
		p, kept, err = KeptPort(workDir)
		if err != nil || p != 0 || kept {
			t.Fatalf("work KeptPort = (%d, %v, %v), want (0, false, nil)", p, kept, err)
		}
		if err := KeepPort(workDir, 41000); err != nil {
			t.Fatal(err)
		}
		p, kept, err = KeptPort(workDir)
		if err != nil || p != 41000 || !kept {
			t.Fatalf("work KeptPort after KeepPort = (%d, %v, %v), want (41000, true, nil)", p, kept, err)
		}
	})

	t.Run("readConfig refuses invalid port values", func(t *testing.T) {
		dir, err := OpenDataDir(filepath.Join(home, "cfg"))
		if err != nil {
			t.Fatal(err)
		}
		for _, bad := range []string{"0", "65536", "1.5", `"80"`, "null"} {
			_ = os.WriteFile(filepath.Join(dir, "pi.json"), []byte(`{"port":`+bad+`}`), 0o600)
			if _, err := ReadConfig(dir); err == nil || !strings.Contains(err.Error(), `"port" must be a port number`) {
				t.Errorf("port=%s: expected port error, got %v", bad, err)
			}
		}
		_ = os.WriteFile(filepath.Join(dir, "pi.json"), []byte(`{}`), 0o600)
		cfg, err := ReadConfig(dir)
		if err != nil || cfg == nil || cfg.Port != nil {
			t.Fatalf("expected empty config, got (%+v, %v)", cfg, err)
		}
	})

	t.Run("readConfig and KeepPort preserve host, remote, lane, and transport fields", func(t *testing.T) {
		dir, err := OpenDataDir(filepath.Join(home, "cfg-preserve"))
		if err != nil {
			t.Fatal(err)
		}
		initial := `{
			"host": "0.0.0.0",
			"allowRemote": true,
			"allowRemoteTerminal": false,
			"allowUserCliExtensions": true,
			"lane": "game-ade",
			"transport": {"active": ["iroh", "lan"]}
		}`
		if err := os.WriteFile(filepath.Join(dir, "pi.json"), []byte(initial), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := KeepPort(dir, 9123); err != nil {
			t.Fatalf("KeepPort: %v", err)
		}
		cfg, err := ReadConfig(dir)
		if err != nil || cfg == nil {
			t.Fatalf("ReadConfig: (%+v, %v)", cfg, err)
		}
		if cfg.Port == nil || *cfg.Port != 9123 {
			t.Fatalf("Port = %v, want 9123", cfg.Port)
		}
		if cfg.Host != "0.0.0.0" {
			t.Fatalf("Host = %q, want 0.0.0.0", cfg.Host)
		}
		if cfg.AllowRemote == nil || !*cfg.AllowRemote {
			t.Fatalf("AllowRemote = %v, want true", cfg.AllowRemote)
		}
		if cfg.AllowRemoteTerminal == nil || *cfg.AllowRemoteTerminal {
			t.Fatalf("AllowRemoteTerminal = %v, want false", cfg.AllowRemoteTerminal)
		}
		if cfg.AllowUserCLIExtensions == nil || !*cfg.AllowUserCLIExtensions {
			t.Fatalf("AllowUserCLIExtensions = %v, want true", cfg.AllowUserCLIExtensions)
		}
		if cfg.Lane != "game-ade" {
			t.Fatalf("Lane = %q, want game-ade", cfg.Lane)
		}
		if !strings.Contains(string(cfg.Transport), `"iroh"`) {
			t.Fatalf("Transport = %s, want iroh preserved", string(cfg.Transport))
		}
	})

	t.Run("dataDir privacy, home/root/parent/sticky checks", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("POSIX permissions")
		}
		if _, err := OpenDataDir(home); err == nil || !strings.Contains(err.Error(), "must be a directory of PiG Roam's own") {
			t.Fatalf("expected home refused, got %v", err)
		}
		if _, err := OpenDataDir("/"); err == nil || !strings.Contains(err.Error(), "must be a directory of PiG Roam's own") {
			t.Fatalf("expected root refused, got %v", err)
		}

		loose := filepath.Join(home, "loose")
		_ = os.Mkdir(loose, 0o755)
		_ = os.Chmod(loose, 0o755)
		if _, err := OpenDataDir(loose); err != nil {
			t.Fatalf("OpenDataDir loose: %v", err)
		}
		info, _ := os.Stat(loose)
		if info.Mode().Perm() != 0o700 {
			t.Fatalf("expected loose dir tightened to 0700, got %o", info.Mode().Perm())
		}

		// World-writable non-sticky parent refused; sticky allowed.
		shared := filepath.Join(home, "shared")
		_ = os.Mkdir(shared, 0o777)
		_ = os.Chmod(shared, 0o777)
		if _, err := OpenDataDir(filepath.Join(shared, "pi")); err == nil || !strings.Contains(err.Error(), "which other users may change") {
			t.Fatalf("expected world-writable non-sticky parent refused, got %v", err)
		}
		_ = os.Chmod(shared, os.ModeSticky|0o777)
		if _, err := OpenDataDir(filepath.Join(shared, "pi")); err != nil {
			t.Fatalf("expected sticky parent allowed, got %v", err)
		}

		// ExistingDataDir rejects non-private dir.
		asked, err := OpenDataDir(filepath.Join(home, "asked"))
		if err != nil {
			t.Fatal(err)
		}
		_ = os.Chmod(asked, 0o755)
		if _, err := ExistingDataDir(asked); err == nil || !strings.Contains(err.Error(), "is not private") {
			t.Fatalf("expected ExistingDataDir to reject 0755, got %v", err)
		}
	})

	t.Run("ensurePrivateStore and writePrivate enforce 0600", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("POSIX permissions")
		}
		dir, err := OpenDataDir(filepath.Join(home, "stores"))
		if err != nil {
			t.Fatal(err)
		}
		db := filepath.Join(dir, "store.sqlite")
		_ = os.WriteFile(db, []byte{}, 0o644)
		_ = os.Chmod(db, 0o644)
		_ = os.WriteFile(db+"-wal", []byte{}, 0o644)
		_ = os.Chmod(db+"-wal", 0o644)
		if err := EnsurePrivateStore(db); err != nil {
			t.Fatal(err)
		}
		for _, p := range []string{db, db + "-wal"} {
			info, _ := os.Stat(p)
			if info.Mode().Perm() != 0o600 {
				t.Errorf("%s mode = %o, want 600", p, info.Mode().Perm())
			}
		}

		secret := filepath.Join(dir, "secret")
		if err := WritePrivate(secret, "new"); err != nil {
			t.Fatal(err)
		}
		raw, _ := os.ReadFile(secret)
		info, _ := os.Stat(secret)
		if string(raw) != "new" || info.Mode().Perm() != 0o600 {
			t.Fatalf("WritePrivate got (%q, %o), want (new, 600)", string(raw), info.Mode().Perm())
		}
	})
}
