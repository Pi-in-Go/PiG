package roamcore

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Pi-in-Go/PiG/chord/next/link"
)

func TestAppPrincipalsAndCallerKey(t *testing.T) {
	if API.Name != "@earendil-works/p4" || !slices.Equal(API.Versions, []string{"v1"}) {
		t.Fatalf("unexpected API: %+v", API)
	}
	if SignInStorage != "pi.sign-in" || HeadSignedOut != "data-p4-signed-out" ||
		PageSignInStorage != "p4.page-sign-in" || LinkProtocol != "p4" ||
		TokenProtocol != "pi.token." || InvitePath != "/_p4/invite/" ||
		SignedInPath != "/_p4/signed-in" || SignOutPath != "/_p4/sign-out" {
		t.Fatalf("sign-in constants mismatch")
	}

	ck, err := CallerKey(ServerPrincipal)
	if err != nil || ck != "server" {
		t.Fatalf("server callerKey = (%q, %v)", ck, err)
	}

	w := WorkerPrincipal("s1")
	if err := ValidatePrincipal(w); err != nil {
		t.Fatalf("validate worker: %v", err)
	}
	ck, err = CallerKey(w)
	if err != nil || ck != "worker:s1" {
		t.Fatalf("worker callerKey = (%q, %v)", ck, err)
	}

	// Same person across different sign-ins yields the same caller key.
	p1 := PersonPrincipal("p1", "Ada", "si-1")
	p2 := PersonPrincipal("p1", "Ada", "si-2")
	p3 := PersonPrincipal("p1", "Ada", "")
	k1, err := CallerKey(p1)
	if err != nil {
		t.Fatalf("person1 callerKey: %v", err)
	}
	k2, _ := CallerKey(p2)
	k3, _ := CallerKey(p3)
	if k1 != "person:p1" || k1 != k2 || k2 != k3 {
		t.Fatalf("expected unified person callerKey, got %q %q %q", k1, k2, k3)
	}

	if err := ValidatePrincipal(P4Principal{Kind: "bogus"}); err == nil {
		t.Fatalf("expected invalid kind error")
	}
	if err := ValidatePrincipal(P4Principal{Kind: PrincipalKindPerson}); err == nil {
		t.Fatalf("expected missing person id error")
	}
	if err := ValidatePrincipal(P4Principal{Kind: PrincipalKindWorker}); err == nil {
		t.Fatalf("expected missing worker session error")
	}
}

func TestAppKindsAndForgetSignIn(t *testing.T) {
	kinds := Kinds()
	if len(kinds) != 3 {
		t.Fatalf("expected 3 kinds, got %d", len(kinds))
	}
	if kinds["server"].Platform != "node" || !slices.Equal(kinds["server"].HostPackages, []string{"@earendil-works/p4/v1", "@earendil-works/p4/v1/server"}) {
		t.Fatalf("unexpected server kind: %+v", kinds["server"])
	}
	if kinds["worker"].Platform != "node" || !slices.Equal(kinds["worker"].HostPackages, []string{"@earendil-works/p4/v1", "@earendil-works/p4/v1/worker"}) {
		t.Fatalf("unexpected worker kind: %+v", kinds["worker"])
	}
	if kinds["web"].Platform != "browser" || len(kinds["web"].HostPackages) != 16 {
		t.Fatalf("unexpected web kind: %+v", kinds["web"])
	}
	if !slices.Contains(kinds["web"].HostPackages, "@base-ui/react/tooltip") ||
		!slices.Contains(kinds["web"].HostPackages, "@earendil-works/elanor-markdown/react") {
		t.Fatalf("missing expected web host packages: %+v", kinds["web"].HostPackages)
	}

	store := NewMemoryStorage()
	store.SetItem(SignInStorage, "tok-1")
	// Different token does not remove tok-1.
	ForgetSignIn(store, "tok-old")
	if v, ok := store.GetItem(SignInStorage); !ok || v != "tok-1" {
		t.Fatalf("expected tok-1 preserved, got (%q, %v)", v, ok)
	}
	// Matching token removes it.
	ForgetSignIn(store, "tok-1")
	if _, ok := store.GetItem(SignInStorage); ok {
		t.Fatalf("expected tok-1 removed")
	}
}

func TestClosingLink(t *testing.T) {
	for _, side := range []string{"peer", "self"} {
		t.Run("closed_by_"+side, func(t *testing.T) {
			inner, peer := link.MemoryLinkPair()
			var mu sync.Mutex
			var heard []string
			done := make(chan struct{})
			cl := NewClosingLink(inner, func() {
				mu.Lock()
				heard = append(heard, "owner")
				mu.Unlock()
				close(done)
			})
			cl.OnClose(func() {
				mu.Lock()
				heard = append(heard, "user")
				mu.Unlock()
			})
			if side == "peer" {
				peer.Close()
			} else {
				cl.Close()
			}
			cl.Close() // second close is a no-op
			<-done

			mu.Lock()
			got := slices.Clone(heard)
			mu.Unlock()
			if !slices.Equal(got, []string{"user", "owner"}) {
				t.Fatalf("expected [user owner], got %v", got)
			}

			lateRan := false
			cl.OnClose(func() { lateRan = true })
			if !lateRan {
				t.Fatalf("listener set after close must run immediately")
			}
		})
	}

	t.Run("passes_messages_both_ways", func(t *testing.T) {
		inner, peer := link.MemoryLinkPair()
		cl := NewClosingLink(inner, func() {})
		gotA := make(chan byte, 1)
		gotB := make(chan byte, 1)
		cl.OnMessage(func(msg []byte) { gotA <- msg[0] })
		peer.OnMessage(func(msg []byte) { gotB <- msg[0] })
		peer.Send([]byte{1})
		cl.Send([]byte{2})
		if b := <-gotA; b != 1 {
			t.Fatalf("expected 1 from peer, got %d", b)
		}
		if b := <-gotB; b != 2 {
			t.Fatalf("expected 2 from link, got %d", b)
		}
		cl.Close()
	})
}

func TestCodemodeWorker(t *testing.T) {
	if got := CodemodeWorkerURL("file:///app/src/worker.ts"); got != "" {
		t.Fatalf("source worker must yield empty codemode url, got %q", got)
	}
	if got := CodemodeWorkerURL("file:///app/dist/worker.js"); got != "file:///app/dist/codemode-worker.js" {
		t.Fatalf("unexpected release url: %q", got)
	}
	if got := CodemodeWorkerURL("/app/dist/worker.js"); got != "/app/dist/codemode-worker.js" {
		t.Fatalf("unexpected release path: %q", got)
	}
	var seen CodemodeWorkerEntry
	if err := RunCodemodeWorker(context.Background(), func(_ context.Context, e CodemodeWorkerEntry) error {
		seen = e
		return nil
	}); err != nil {
		t.Fatalf("RunCodemodeWorker: %v", err)
	}
	if seen.Module != CodemodeWorkerModule || seen.File != CodemodeWorkerFile {
		t.Fatalf("unexpected entry: %+v", seen)
	}
	if err := RunCodemodeWorker(context.Background(), nil); err == nil {
		t.Fatalf("expected error on nil runner")
	}
}

func TestInstallFilesOfAndMetadata(t *testing.T) {
	root := filepath.Join(t.TempDir(), "p4")
	dist := filepath.Join(root, "dist")

	src := FilesOf(filepath.Join(root, "src", "install.ts"))
	if src.Root != root || src.Installed ||
		src.Plugins != filepath.Join(root, "plugins") ||
		src.Worker.Entry != filepath.Join(root, "src", "worker.ts") ||
		src.Web != filepath.Join(root, "src", "web", "page.tsx") {
		t.Fatalf("unexpected source layout: %+v", src)
	}
	if src.Command[len(src.Command)-1] != filepath.Join(root, "src", "bin.ts") {
		t.Fatalf("unexpected source command: %v", src.Command)
	}
	if !slices.Equal(src.Worker.ExecArgv[len(src.Worker.ExecArgv)-len(WorkerV8Flags):], WorkerV8Flags) {
		t.Fatalf("worker execArgv missing V8 flags suffix: %v", src.Worker.ExecArgv)
	}

	for _, file := range []string{
		filepath.Join(dist, "main.js"),
		filepath.Join(dist, "src", "install.js"),
	} {
		built := FilesOf(file)
		if built.Root != root || !built.Installed ||
			built.Plugins != filepath.Join(root, "plugins") ||
			built.Worker.Entry != filepath.Join(dist, "worker.js") ||
			built.Web != filepath.Join(dist, "src", "web", "page.js") ||
			!slices.Equal(built.Command, []string{filepath.Join(dist, "p4.js")}) ||
			!slices.Equal(built.Supervisor, []string{filepath.Join(dist, "supervisor.js")}) {
			t.Fatalf("unexpected built layout for %s: %+v", file, built)
		}
		if !slices.Equal(built.Worker.ExecArgv[len(built.Worker.ExecArgv)-len(WorkerV8Flags):], WorkerV8Flags) {
			t.Fatalf("built worker execArgv missing V8 flags: %v", built.Worker.ExecArgv)
		}
	}

	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "package.json"), []byte(`{"name":"p4","version":"0.4.2"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	ver, err := VersionFrom(root)
	if err != nil || ver != "0.4.2" {
		t.Fatalf("VersionFrom = (%q, %v)", ver, err)
	}
	api, err := PluginAPIFor(root)
	if err != nil {
		t.Fatalf("PluginAPIFor: %v", err)
	}
	if api.Name != API.Name || !slices.Equal(api.Files.Modules, []string{"server", "worker", "web", "testing"}) ||
		!slices.Equal(api.Files.Conditions, []string{"source"}) {
		t.Fatalf("unexpected PluginAPI: %+v", api)
	}
}

func TestInstallableFilesHeadAndCSP(t *testing.T) {
	pub := t.TempDir()
	writeSyntheticPublicDir(t, pub)

	files, err := InstallableFiles(pub)
	if err != nil {
		t.Fatalf("InstallableFiles: %v", err)
	}
	if len(files) != 8 {
		t.Fatalf("expected 8 installable files, got %d", len(files))
	}

	expected := []struct {
		path  string
		mime  string
		cache string
		disp  AssetDisposition
	}{
		{"/manifest.webmanifest", "application/manifest+json", ADay, DispositionInline},
		{"/icons/favicon.svg", "image/svg+xml", ADay, DispositionInline},
		{"/icons/apple-touch-icon.png", "image/png", ADay, DispositionInline},
		{"/icons/icon-192.png", "image/png", ADay, DispositionInline},
		{"/icons/icon-512.png", "image/png", ADay, DispositionInline},
		{"/apple-touch-icon.png", "image/png", ADay, DispositionInline},
		{"/apple-touch-icon-precomposed.png", "image/png", ADay, DispositionInline},
		{"/sw.js", "text/javascript; charset=utf-8", "no-cache", DispositionAttachment},
	}
	for _, want := range expected {
		got, ok := files[want.path]
		if !ok {
			t.Fatalf("missing asset %s", want.path)
		}
		if got.Mime != want.mime || got.CacheControl != want.cache || got.Disposition != want.disp || len(got.Bytes) == 0 {
			t.Fatalf("asset %s mismatch: %+v", want.path, got)
		}
	}

	if len(InstallableHead) != 8 {
		t.Fatalf("expected 8 InstallableHead tags, got %d", len(InstallableHead))
	}
	csp := InstallableCSP()
	if !slices.Equal(csp["manifest-src"], []string{"'self'"}) || !slices.Equal(csp["worker-src"], []string{"'self'"}) {
		t.Fatalf("unexpected InstallableCSP: %+v", csp)
	}
}

func TestDaemonsOf(t *testing.T) {
	linux := System{Platform: "linux", Arch: "arm64"}
	darwin := System{Platform: "darwin", Arch: "x64"}
	win := System{Platform: "windows", Arch: "x64"}

	binWith := func(dir, name string, systems []System) string {
		bin := filepath.Join(dir, name)
		if err := os.MkdirAll(bin, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, s := range systems {
			sub := filepath.Join(bin, "pi-env-"+s.Platform+"-"+s.Arch)
			if err := os.MkdirAll(sub, 0o755); err != nil {
				t.Fatal(err)
			}
			fname := "pi-env"
			if s.Platform == "windows" {
				fname = "pi-env.exe"
			}
			if err := os.WriteFile(filepath.Join(sub, fname), nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return bin
	}
	targetWith := func(dir string, profiles []string) string {
		target := filepath.Join(dir, "target")
		for _, prof := range profiles {
			p := filepath.Join(target, prof)
			if err := os.MkdirAll(p, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(p, "pi-env"), nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return target
	}
	strPtr := func(s string) *string { return &s }

	t.Run("variable_first_through_symlink", func(t *testing.T) {
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		named := binWith(dir, "named", []System{linux})
		checkout := targetWith(dir, []string{"release"})
		installed := binWith(dir, "installed", []System{linux})
		namedPath := named
		if runtime.GOOS != "windows" {
			linkPath := filepath.Join(dir, "link")
			if err := os.Symlink(named, linkPath); err != nil {
				t.Fatal(err)
			}
			namedPath = linkPath
		}
		d, err := DaemonsOf(DaemonPlaces{Named: strPtr(namedPath), Checkout: checkout, Installed: installed, System: &linux})
		if err != nil {
			t.Fatal(err)
		}
		want := filepath.Join(named, "pi-env-linux-arm64", "pi-env")
		if d.Local != want {
			t.Fatalf("got %q, want %q", d.Local, want)
		}
	})

	t.Run("checkout_release_then_debug_before_installed", func(t *testing.T) {
		dir := t.TempDir()
		installed := binWith(dir, "installed", []System{linux})
		both := targetWith(dir, []string{"release", "debug"})
		d, err := DaemonsOf(DaemonPlaces{Checkout: both, Installed: installed, System: &linux})
		if err != nil {
			t.Fatal(err)
		}
		if d.Local != filepath.Join(both, "release", "pi-env") {
			t.Fatalf("expected release build first, got %q", d.Local)
		}
		if err := os.RemoveAll(filepath.Join(both, "release")); err != nil {
			t.Fatal(err)
		}
		d, err = DaemonsOf(DaemonPlaces{Checkout: both, Installed: installed, System: &linux})
		if err != nil {
			t.Fatal(err)
		}
		if d.Local != filepath.Join(both, "debug", "pi-env") {
			t.Fatalf("expected debug build second, got %q", d.Local)
		}
	})

	t.Run("installed_package_including_windows", func(t *testing.T) {
		dir := t.TempDir()
		installed := binWith(dir, "installed", []System{linux, win})
		d, err := DaemonsOf(DaemonPlaces{Installed: installed, System: &linux})
		if err != nil {
			t.Fatal(err)
		}
		if d.Local != filepath.Join(installed, "pi-env-linux-arm64", "pi-env") {
			t.Fatalf("got %q", d.Local)
		}
		dw, err := DaemonsOf(DaemonPlaces{Installed: installed, System: &win})
		if err != nil {
			t.Fatal(err)
		}
		if dw.Local != filepath.Join(installed, "pi-env-windows-x64", "pi-env.exe") {
			t.Fatalf("got %q", dw.Local)
		}
	})

	t.Run("variable_is_only_place_when_set", func(t *testing.T) {
		dir := t.TempDir()
		named := binWith(dir, "named", nil)
		checkout := targetWith(dir, []string{"release", "debug"})
		installed := binWith(dir, "installed", []System{linux})
		d, err := DaemonsOf(DaemonPlaces{Named: strPtr(named), Checkout: checkout, Installed: installed, System: &linux})
		if err != nil {
			t.Fatal(err)
		}
		if d.Local != "" {
			t.Fatalf("expected empty when named dir lacks daemon, got %q", d.Local)
		}
	})

	t.Run("regular_file_through_valid_links", func(t *testing.T) {
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		installed := filepath.Join(dir, "installed")
		checkout := filepath.Join(dir, "target")
		if err := os.MkdirAll(filepath.Join(installed, "pi-env-linux-arm64", "pi-env"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(checkout, "release", "pi-env"), 0o755); err != nil {
			t.Fatal(err)
		}
		d, err := DaemonsOf(DaemonPlaces{Checkout: checkout, Installed: installed, System: &linux})
		if err != nil {
			t.Fatal(err)
		}
		if d.Local != "" {
			t.Fatalf("directory must not count as daemon, got %q", d.Local)
		}

		if runtime.GOOS != "windows" {
			named := filepath.Join(dir, "named")
			if err := os.MkdirAll(filepath.Join(named, "pi-env-linux-arm64"), 0o755); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(dir, "nowhere")
			sym := filepath.Join(named, "pi-env-linux-arm64", "pi-env")
			if err := os.Symlink(target, sym); err != nil {
				t.Fatal(err)
			}
			d, err = DaemonsOf(DaemonPlaces{Named: strPtr(named), Checkout: checkout, Installed: installed, System: &linux})
			if err != nil {
				t.Fatal(err)
			}
			if d.Local != "" {
				t.Fatalf("broken symlink must return empty, got %q", d.Local)
			}
			if err := os.WriteFile(target, nil, 0o644); err != nil {
				t.Fatal(err)
			}
			d, err = DaemonsOf(DaemonPlaces{Named: strPtr(named), Checkout: checkout, Installed: installed, System: &linux})
			if err != nil {
				t.Fatal(err)
			}
			if d.Local != sym {
				t.Fatalf("valid symlink must resolve to %q, got %q", sym, d.Local)
			}
		}
	})

	t.Run("systemOf_and_missing_places", func(t *testing.T) {
		if _, ok := SystemOf("freebsd", "x64"); ok {
			t.Fatalf("freebsd must be unsupported")
		}
		if _, ok := SystemOf("linux", "ia32"); ok {
			t.Fatalf("ia32 must be unsupported")
		}
		got, ok := SystemOf("win32", "arm64")
		if !ok || got != (System{Platform: "windows", Arch: "arm64"}) {
			t.Fatalf("win32/arm64 = (%+v, %v)", got, ok)
		}
		d, err := DaemonsOf(DaemonPlaces{System: &linux})
		if err != nil || d.Local != "" {
			t.Fatalf("empty places = (%+v, %v)", d, err)
		}
		d, err = DaemonsOf(DaemonPlaces{Installed: t.TempDir()})
		if err != nil || d.Local != "" {
			t.Fatalf("nil system = (%+v, %v)", d, err)
		}
	})

	t.Run("refuses_invalid_named_variable", func(t *testing.T) {
		dir := t.TempDir()
		f := filepath.Join(dir, "file")
		if err := os.WriteFile(f, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		for _, named := range []string{filepath.Join(dir, "missing"), f, ""} {
			for _, sys := range []*System{&linux, nil} {
				_, err := DaemonsOf(DaemonPlaces{Named: strPtr(named), System: sys})
				if err == nil || !strings.Contains(err.Error(), "P4_PI_ENV_DAEMONS names no directory") {
					t.Fatalf("expected P4_PI_ENV_DAEMONS error for named=%q, got %v", named, err)
				}
			}
		}
	})

	t.Run("another_systems_daemon", func(t *testing.T) {
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		named := binWith(dir, "named", []System{darwin})
		installed := binWith(dir, "installed", []System{darwin, linux})
		d, err := DaemonsOf(DaemonPlaces{Named: strPtr(named), Installed: installed, System: &linux})
		if err != nil {
			t.Fatal(err)
		}
		if d.For(darwin) != filepath.Join(named, "pi-env-darwin-x64", "pi-env") {
			t.Fatalf("got %q", d.For(darwin))
		}
		if d.For(linux) != "" {
			t.Fatalf("named must be only place, got %q", d.For(linux))
		}

		checkout := targetWith(dir, []string{"debug"})
		installed2 := binWith(dir, "installed2", []System{darwin})
		d2, err := DaemonsOf(DaemonPlaces{Checkout: checkout, Installed: installed2, System: &linux})
		if err != nil {
			t.Fatal(err)
		}
		if d2.For(darwin) != filepath.Join(installed2, "pi-env-darwin-x64", "pi-env") {
			t.Fatalf("other system must use installed bin, got %q", d2.For(darwin))
		}
		if d2.For(linux) != filepath.Join(checkout, "debug", "pi-env") {
			t.Fatalf("this machine must use checkout build, got %q", d2.For(linux))
		}
		if d2.For(System{Platform: "windows", Arch: "arm64"}) != "" {
			t.Fatalf("missing system must return empty")
		}
	})
}

func writeSyntheticPublicDir(t *testing.T, pub string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(pub, "icons"), 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"manifest.webmanifest":       `{"name":"Pi","start_url":"/","display":"standalone","icons":[]}`,
		"icons/favicon.svg":          `<svg xmlns="http://www.w3.org/2000/svg"></svg>`,
		"icons/apple-touch-icon.png": "PNGDATA-APPLE",
		"icons/icon-192.png":         "PNGDATA-192",
		"icons/icon-512.png":         "PNGDATA-512",
		"sw.js":                      `self.addEventListener("fetch", () => {});`,
	}
	for rel, body := range files {
		if err := os.WriteFile(filepath.Join(pub, filepath.FromSlash(rel)), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
