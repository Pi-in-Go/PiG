package testingkit_test

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamapi"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamapi/testingkit"
	"github.com/Pi-in-Go/PiG/chord/next/data"
)

func TestIDsAndWaits(t *testing.T) {
	if testingkit.RootConversation != "1" {
		t.Fatalf("RootConversation = %q", testingkit.RootConversation)
	}
	if testingkit.IDs.Workspace("w") != "w" ||
		testingkit.IDs.Session("s") != "s" ||
		testingkit.IDs.Thing("t") != "t" ||
		testingkit.IDs.Person("p") != "p" ||
		testingkit.IDs.Group("g") != "g" ||
		testingkit.IDs.EpochMs(5) != 5 ||
		testingkit.IDs.View("a.b") != "a.b" ||
		testingkit.IDs.Entry(3) != 3 {
		t.Fatalf("IDs constructors mismatch")
	}

	wt := testingkit.NewWaitTracker(t)
	ctx := testingkit.Within("step-1", context.Background(), wt)
	if ctx == nil || len(wt.Waits()) != 1 || wt.Waits()[0] != "step-1" {
		t.Fatalf("unexpected WaitTracker waits: %v", wt.Waits())
	}

	attempts := 0
	evCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	got, err := testingkit.Eventually(evCtx, func() (int, error) {
		attempts++
		return attempts, nil
	}, func(v int) bool { return v >= 3 })
	if err != nil || got != 3 {
		t.Fatalf("Eventually = (%d, %v)", got, err)
	}
}

func TestFramesDecoderAndRecorder(t *testing.T) {
	// Release frame (kind=2, id=7)
	rel := testingkit.FrameOf([]byte{2, 7})
	if rel.Kind != testingkit.SentFrameRelease || rel.ID != 7 {
		t.Fatalf("release frame = %+v", rel)
	}
	// Call frame (kind=3, id=130 -> varint [0x82, 0x01])
	call := testingkit.FrameOf([]byte{3, 0x82, 0x01})
	if call.Kind != testingkit.SentFrameCall || call.ID != 130 {
		t.Fatalf("call frame = %+v", call)
	}
	// Follow frame (kind=19, id=4)
	fol := testingkit.FrameOf([]byte{19, 4})
	if fol.Kind != testingkit.SentFrameFollow || fol.ID != 4 {
		t.Fatalf("follow frame = %+v", fol)
	}
	// Hold frame: kind=1, id=1, contract="pi.notes", version=1, 8-byte fingerprint, params='{"x":1}' (len=7 -> prefix=14)
	contract := "pi.notes"
	params := `{"x":1}`
	var holdBytes []byte
	holdBytes = append(holdBytes, 1, 1, byte(len(contract)))
	holdBytes = append(holdBytes, []byte(contract)...)
	holdBytes = append(holdBytes, 1)                      // version
	holdBytes = append(holdBytes, 1, 2, 3, 4, 5, 6, 7, 8) // fingerprint
	holdBytes = append(holdBytes, byte(len(params)*2))    // uncompressed prefix
	holdBytes = append(holdBytes, []byte(params)...)
	hold := testingkit.FrameOf(holdBytes)
	if hold.Kind != testingkit.SentFrameHold || hold.ID != 1 || hold.Contract != contract || hold.Params != params {
		t.Fatalf("hold frame = %+v", hold)
	}

	// Gate + Release ordering
	var forwarded [][]byte
	rec := testingkit.NewFrameRecorder(func(b []byte) {
		forwarded = append(forwarded, b)
	})
	rec.Send([]byte{2, 1})
	rec.Gate("pi.notes")
	rec.Send(holdBytes)
	rec.Send([]byte{3, 2})
	if len(rec.SentFrames()) != 1 || len(rec.HeldFrames()) != 2 || len(forwarded) != 1 {
		t.Fatalf("gate counts mismatch: sent=%d held=%d fwd=%d", len(rec.SentFrames()), len(rec.HeldFrames()), len(forwarded))
	}
	rec.Release(1)
	if len(rec.SentHolds()) != 1 || len(rec.HeldFrames()) != 1 || len(forwarded) != 2 {
		t.Fatalf("partial release mismatch")
	}
	rec.Release(0)
	if len(rec.SentFrames()) != 3 || len(rec.HeldFrames()) != 0 || len(forwarded) != 3 {
		t.Fatalf("full release mismatch")
	}
}

func TestFauxModelProvider(t *testing.T) {
	ans := testingkit.CallAnswer("pi__notes__add", map[string]any{"text": "hi"})
	if !strings.HasPrefix(ans, testingkit.CallPrefix) {
		t.Fatalf("CallAnswer = %q", ans)
	}
	toolMsg := testingkit.AnswerOf(ans)
	if toolMsg.StopReason != ai.StopReasonToolUse {
		t.Fatalf("expected toolUse stopReason, got %v", toolMsg.StopReason)
	}
	textMsg := testingkit.AnswerOf("call me tomorrow")
	if textMsg.StopReason == ai.StopReasonToolUse {
		t.Fatalf("plain text starting with 'call ' must not be treated as a tool call")
	}

	store := testingkit.NewFauxScriptStore()
	store.Put("p1", []string{"one", "two"})
	env, err := testingkit.FauxAuthorize(store, "p1")
	if err != nil || !strings.Contains(env[testingkit.ScriptEnv], "one") {
		t.Fatalf("FauxAuthorize = (%+v, %v)", env, err)
	}
	if err := testingkit.FauxSignInAgain(); err == nil {
		t.Fatalf("FauxSignInAgain should return error")
	}
	if ce, ok := data.IsChordError(testingkit.FauxSignInAgain()); !ok || ce.Code != data.CodeInvalid {
		t.Fatalf("expected invalid ChordError from FauxSignInAgain")
	}
	faux := testingkit.Scripted(env)
	defer faux.Unregister()
	if len(faux.Models()) != 2 {
		t.Fatalf("expected 2 faux models, got %d", len(faux.Models()))
	}
}

func TestRefusedHelper(t *testing.T) {
	ce := data.Forbidden("no access", deltaMessageDetails("p4.denied.key"))
	if err := testingkit.Refused(ce, data.CodeForbidden, "p4.denied.key"); err != nil {
		t.Fatalf("Refused failed: %v", err)
	}
	if err := testingkit.Refused(ce, data.CodeInvalid); err == nil {
		t.Fatalf("expected mismatch error for wrong code")
	}
}

func deltaMessageDetails(key string) any {
	return map[string]any{
		"message": map[string]any{
			"key": key,
		},
	}
}

// Synthetic in-memory VaultBackend verified against VaultBackendCases.
type memVaultBackend struct {
	mu   sync.Mutex
	keys map[roamapi.ThingID][]byte
}

func (m *memVaultBackend) ProvisionKey(vault roamapi.ThingID, _ context.Context) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.keys == nil {
		m.keys = make(map[roamapi.ThingID][]byte)
	}
	key, exists := m.keys[vault]
	if !exists {
		key = make([]byte, testingkit.SecretKeyBytes)
		if _, err := rand.Read(key); err != nil {
			return "", err
		}
		m.keys[vault] = key
	}
	sum := sha256.Sum256(key)
	return hex.EncodeToString(sum[:]), nil
}

func (m *memVaultBackend) LoadKey(vault roamapi.ThingID, fingerprint string, _ context.Context) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key, exists := m.keys[vault]
	if !exists {
		return nil, &roamapi.SafeError{Code: testingkit.ErrKeyMissingCode, Message: "missing key"}
	}
	sum := sha256.Sum256(key)
	if hex.EncodeToString(sum[:]) != fingerprint {
		return nil, &roamapi.SafeError{Code: testingkit.ErrKeyMissingCode, Message: "fingerprint mismatch"}
	}
	cp := make([]byte, len(key))
	copy(cp, key)
	return cp, nil
}

func TestVaultKitCases(t *testing.T) {
	testingkit.VaultBackendCases(t, "mem-vault", func(t *testing.T) testingkit.VaultUnderTest {
		return testingkit.VaultUnderTest{
			Backend: &memVaultBackend{},
			Vaults:  [2]roamapi.ThingID{"v1", "v2"},
		}
	})
}

// Synthetic tempDir-backed MachineConnector verified against MachineConnectorCases.
type localTestConnector struct {
	home string
}

type localTestConn struct {
	host testingkit.MachineHost
}

func (c *localTestConn) Host() testingkit.MachineHost { return c.host }
func (c *localTestConn) Close()                       {}

type localTestEnv struct{}

func (e *localTestEnv) FileInfo(path string, _ context.Context) (testingkit.MachineFileInfo, error) {
	st, err := os.Stat(path)
	if err != nil {
		return testingkit.MachineFileInfo{}, err
	}
	if st.IsDir() {
		return testingkit.MachineFileInfo{Kind: "directory"}, nil
	}
	return testingkit.MachineFileInfo{Kind: "file"}, nil
}

func (e *localTestEnv) Exec(cmd []string, opts testingkit.MachineExecOptions, ctx context.Context) (testingkit.MachineExecResult, error) {
	c := exec.CommandContext(ctx, cmd[0], cmd[1:]...)
	c.Dir = opts.Cwd
	out, err := c.CombinedOutput()
	if opts.OnOutput != nil && len(out) > 0 {
		opts.OnOutput(string(out))
	}
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return testingkit.MachineExecResult{ExitCode: exitErr.ExitCode()}, nil
		}
		return testingkit.MachineExecResult{}, err
	}
	return testingkit.MachineExecResult{ExitCode: 0}, nil
}

func (e *localTestEnv) CreateTempDir(prefix string, _ context.Context) (string, error) {
	return os.MkdirTemp("", prefix)
}

func (e *localTestEnv) JoinPath(parts []string, _ context.Context) (string, error) {
	return filepath.Join(parts...), nil
}

func (e *localTestEnv) WriteFile(path, content string, _ context.Context) error {
	return os.WriteFile(path, []byte(content), 0o600)
}

func (e *localTestEnv) ReadTextFile(path string, _ context.Context) (string, error) {
	b, err := os.ReadFile(path)
	return string(b), err
}

func (e *localTestEnv) Remove(path string, recursive, _ bool, _ context.Context) error {
	if recursive {
		return os.RemoveAll(path)
	}
	return os.Remove(path)
}

func (c *localTestConnector) Connect(_ string, _ context.Context) (testingkit.MachineConnection, error) {
	return &localTestConn{
		host: testingkit.MachineHost{
			Platform: runtime.GOOS,
			Home:     c.home,
			Hidden:   []string{filepath.Join(c.home, ".ssh")},
			Env:      &localTestEnv{},
		},
	}, nil
}

func TestMachineKitCases(t *testing.T) {
	testingkit.MachineConnectorCases(t, "local-temp", func(t *testing.T) testingkit.MachineUnderTest {
		return testingkit.MachineUnderTest{
			Connector: &localTestConnector{home: t.TempDir()},
			Machine:   "m1",
		}
	})
}

func TestPageWorldHelpers(t *testing.T) {
	ctx := context.Background()
	pw, err := testingkit.NewPageWorld(testingkit.PageWorldOptions{
		Name: "Anna",
		As:   testingkit.PageWorldEditor,
	}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = pw.Close(ctx) }()

	if pw.Team == "" || pw.PersonID == "" {
		t.Fatalf("unexpected PageWorld state: %+v", pw)
	}
	sub, err := pw.WorkspaceMake("Sub", pw.Team)
	if err != nil || sub == "" {
		t.Fatalf("WorkspaceMake = (%q, %v)", sub, err)
	}
	if err := pw.Rename(pw.Team, roamapi.WorkspaceAsOrThing(sub), "RenamedSub"); err != nil {
		t.Fatalf("Rename workspace failed: %v", err)
	}
	probeURL := pw.ProbeURL("sheets", map[string]string{"mode": "wide"})
	if !strings.Contains(probeURL, "/w/"+string(pw.Team)+"?") || !strings.Contains(probeURL, "probe=sheets") {
		t.Fatalf("ProbeURL = %q", probeURL)
	}
}
