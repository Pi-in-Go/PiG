//go:build windows

package subprocess

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/Pi-in-Go/PiG/internal/testenv"
)

type windowsTokenOwner struct {
	Owner *windows.SID
}

// currentProcessTokenOwners returns the current process token's user SID
// (TokenUser) and default owner SID (TokenOwner). On elevated Windows
// processes (such as CI runners), newly created directories can be owned by
// TokenOwner (for example BUILTIN\Administrators) rather than TokenUser.
func currentProcessTokenOwners(t *testing.T) (userSID, ownerSID *windows.SID) {
	t.Helper()
	token, err := windows.OpenCurrentProcessToken()
	if err != nil {
		t.Fatalf("OpenCurrentProcessToken: %v", err)
	}
	defer func() { _ = token.Close() }()

	tu, err := token.GetTokenUser()
	if err != nil {
		t.Fatalf("GetTokenUser: %v", err)
	}
	userSID, err = tu.User.Sid.Copy()
	if err != nil {
		t.Fatalf("copy TokenUser SID: %v", err)
	}

	n := uint32(64)
	for {
		buf := make([]byte, n)
		err := windows.GetTokenInformation(token, windows.TokenOwner, &buf[0], uint32(len(buf)), &n)
		if err == nil {
			to := (*windowsTokenOwner)(unsafe.Pointer(&buf[0]))
			if to.Owner == nil {
				t.Fatal("TokenOwner SID is nil")
			}
			ownerSID, err = to.Owner.Copy()
			runtime.KeepAlive(buf)
			if err != nil {
				t.Fatalf("copy TokenOwner SID: %v", err)
			}
			return userSID, ownerSID
		}
		if !errors.Is(err, windows.ERROR_INSUFFICIENT_BUFFER) || n <= uint32(len(buf)) {
			t.Fatalf("GetTokenInformation(TokenOwner): %v", err)
		}
	}
}

// assertDirOwnedByCurrentToken verifies that path is an existing directory
// whose Windows security owner matches either the current process token's
// TokenUser or its configured TokenOwner. This checks ownership only and makes
// no claim about full DACL privacy.
func assertDirOwnedByCurrentToken(t *testing.T, path string, userSID, ownerSID *windows.SID) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %q: %v", path, err)
	}
	if !info.IsDir() {
		t.Fatalf("%q is not a directory", path)
	}
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		t.Fatalf("GetNamedSecurityInfo(%q): %v", path, err)
	}
	owner, _, err := sd.Owner()
	if err != nil {
		t.Fatalf("sd.Owner(%q): %v", path, err)
	}
	if owner == nil || (!owner.Equals(userSID) && (ownerSID == nil || !owner.Equals(ownerSID))) {
		t.Fatalf("directory %q owner %v does not match process token user %v or token owner %v", path, owner, userSID, ownerSID)
	}
}

func verifyLiveUnixListener(t *testing.T, listener net.Listener, path string) {
	t.Helper()
	accepted := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err == nil {
			err = conn.Close()
		}
		accepted <- err
	}()
	client, err := net.Dial("unix", path)
	if err != nil {
		_ = listener.Close()
		<-accepted
		t.Fatalf("dial %q: %v", path, err)
	}
	if err := client.Close(); err != nil {
		t.Fatalf("close client for %q: %v", path, err)
	}
	if err := <-accepted; err != nil {
		t.Fatalf("accept on %q: %v", path, err)
	}
}

func verifyWindowsHostSocketIsolationAndLifetime(t *testing.T, wantBase, wantPathContains string) {
	t.Helper()
	userSID, ownerSID := currentProcessTokenOwners(t)

	firstCwd, secondCwd, configRoot := t.TempDir(), t.TempDir(), t.TempDir()
	first := NewHostWithConfigRoot(firstCwd, filepath.Join(configRoot, "config with spaces"))
	second := NewHostWithConfigRoot(secondCwd, filepath.Join(configRoot, "other config"))
	t.Cleanup(func() {
		first.Shutdown("cleanup")
		second.Shutdown("cleanup")
	})

	firstPath, err := first.newSocketPath()
	if err != nil {
		t.Fatal(err)
	}
	secondPath, err := second.newSocketPath()
	if err != nil {
		t.Fatal(err)
	}
	if firstPath == secondPath {
		t.Fatalf("independent hosts reused socket path %q", firstPath)
	}

	firstRuntimeDir := first.sockRuntimeDir
	secondRuntimeDir := second.sockRuntimeDir
	if firstRuntimeDir == "" || secondRuntimeDir == "" {
		t.Fatalf("expected non-empty runtime dirs, got first=%q second=%q", firstRuntimeDir, secondRuntimeDir)
	}
	if firstRuntimeDir == secondRuntimeDir {
		t.Fatalf("independent hosts reused runtime directory %q", firstRuntimeDir)
	}
	for _, dir := range []string{firstRuntimeDir, secondRuntimeDir} {
		if filepath.Dir(dir) != wantBase {
			t.Fatalf("runtime directory %q is not below %q", dir, wantBase)
		}
	}
	for _, dir := range []string{wantBase, firstRuntimeDir, secondRuntimeDir} {
		assertDirOwnedByCurrentToken(t, dir, userSID, ownerSID)
	}

	for _, path := range []string{firstPath, secondPath} {
		if len([]byte(path)) > unixSocketPathLimit("windows") {
			t.Fatalf("Windows AF_UNIX path has %d bytes: %q", len([]byte(path)), path)
		}
		if wantPathContains != "" && !strings.Contains(path, wantPathContains) {
			t.Fatalf("socket path did not preserve %q: %q", wantPathContains, path)
		}
	}

	firstListener, err := net.Listen("unix", firstPath)
	if err != nil {
		t.Fatalf("listen on %q: %v", firstPath, err)
	}
	t.Cleanup(func() { _ = firstListener.Close() })
	verifyLiveUnixListener(t, firstListener, firstPath)

	secondListener, err := net.Listen("unix", secondPath)
	if err != nil {
		t.Fatalf("listen on %q: %v", secondPath, err)
	}
	t.Cleanup(func() { _ = secondListener.Close() })
	verifyLiveUnixListener(t, secondListener, secondPath)

	if err := firstListener.Close(); err != nil {
		t.Fatal(err)
	}
	first.Shutdown("test")
	if _, statErr := os.Stat(firstRuntimeDir); !os.IsNotExist(statErr) {
		t.Fatalf("socket runtime directory remains after shutdown: %q (%v)", firstRuntimeDir, statErr)
	}

	// Peer shutdown must not remove or disrupt the sibling host's runtime directory or live socket.
	assertDirOwnedByCurrentToken(t, secondRuntimeDir, userSID, ownerSID)
	if _, statErr := os.Lstat(secondPath); statErr != nil {
		t.Fatalf("sibling host socket removed by peer shutdown: %q (%v)", secondPath, statErr)
	}
	verifyLiveUnixListener(t, secondListener, secondPath)

	// A fresh generation on the surviving host remains usable after peer shutdown.
	secondNextPath, err := second.newSocketPath()
	if err != nil {
		t.Fatalf("newSocketPath after peer shutdown: %v", err)
	}
	if secondNextPath == secondPath {
		t.Fatalf("fresh generation reused socket path %q", secondNextPath)
	}
	if filepath.Dir(secondNextPath) != secondRuntimeDir {
		t.Fatalf("fresh generation socket %q left runtime directory %q", secondNextPath, secondRuntimeDir)
	}
	if len([]byte(secondNextPath)) > unixSocketPathLimit("windows") {
		t.Fatalf("Windows AF_UNIX path has %d bytes: %q", len([]byte(secondNextPath)), secondNextPath)
	}
	if wantPathContains != "" && !strings.Contains(secondNextPath, wantPathContains) {
		t.Fatalf("fresh generation socket path did not preserve %q: %q", wantPathContains, secondNextPath)
	}
	secondNextListener, err := net.Listen("unix", secondNextPath)
	if err != nil {
		t.Fatalf("listen on fresh generation %q: %v", secondNextPath, err)
	}
	t.Cleanup(func() { _ = secondNextListener.Close() })
	verifyLiveUnixListener(t, secondNextListener, secondNextPath)

	if err := secondNextListener.Close(); err != nil {
		t.Fatal(err)
	}
	if err := secondListener.Close(); err != nil {
		t.Fatal(err)
	}
	second.Shutdown("test")
	if _, statErr := os.Stat(secondRuntimeDir); !os.IsNotExist(statErr) {
		t.Fatalf("socket runtime directory remains after shutdown: %q (%v)", secondRuntimeDir, statErr)
	}
}

func TestWindowsUnixSocketPathsAreShortIsolatedAndCleaned(t *testing.T) {
	// A short directory whose name has spaces is the temporary directory, so <TEMP>\pig keeps every socket path the Host
	// can produce (<TEMP>\pig\h<uint32>\<count>.s) within the AF_UNIX limit whatever length TEMP has on this machine.
	base := testenv.ShortTempDir(t, "pig ext ")
	t.Setenv("TEMP", base)
	t.Setenv("TMP", base)
	t.Setenv("TMPDIR", base)
	socketDir := filepath.Join(base, "pig")
	if len(socketDir)+worstRuntimeSocketSuffix > unixSocketPathLimit("windows") {
		t.Fatalf("test temp directory %q is too deep to keep its socket directory", socketDir)
	}

	verifyWindowsHostSocketIsolationAndLifetime(t, socketDir, "pig ext ")
}

// A TEMP too deep for the socket paths below it makes the Host use %LOCALAPPDATA%\pig\s, so the extension still starts.
func TestWindowsUnixSocketPathsFallBackWhenTempIsTooLong(t *testing.T) {
	// Both ShortTempDir calls precede the LOCALAPPDATA override: under a long TEMP ShortTempDir falls back to
	// %LOCALAPPDATA%\pig\s, and below the overridden directory the fallback exceeds its own length bound.
	deep := filepath.Join(testenv.ShortTempDir(t, "pig deep "), strings.Repeat("d", unixSocketPathLimit("windows")))
	localAppData := testenv.ShortTempDir(t, "pig local ")
	t.Setenv("LOCALAPPDATA", localAppData)
	if err := os.MkdirAll(deep, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEMP", deep)
	t.Setenv("TMP", deep)
	t.Setenv("TMPDIR", deep)

	verifyWindowsHostSocketIsolationAndLifetime(t, filepath.Join(localAppData, "pig", "s"), "")
}
