// This file ports upstream apps/p4/src/server.ts: the server bootstrap's
// registries (WorkerRunners, WorkerRunnerWraps, LinkOpened,
// SignedOutPageScripts, ServerCommands), composed UsedRunner & StartWorker
// retry loop, route admission, link-opened sign-in gating, LIFO closeAll,
// local-socket request answering, page HTML & signed-out head script
// generation, home folder validation, listen error formatting, and public
// page asset loading & routing.
package roamcore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/next/link"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
)

// IdleMS is how long a worker idles before stopping itself by default (5 min).
const IdleMS = 5 * 60_000

// PageStylesheets lists the stylesheets linked by every p4 page in order
// (upstream apps/p4/src/server.ts:771-776).
var PageStylesheets = []string{
	"/fonts/elanor/niphra-sans.css",
	"/fonts/elanor/niphra-serif.css",
	"/fonts/elanor/niphra-mono.css",
	"/tokens.css",
}

// ServerModules lists the API specifiers evaluated into server plugin facets.
var ServerModules = []string{
	"@earendil-works/p4/v1",
	"@earendil-works/p4/v1/server",
}

// PageAssetMimeTypes maps extensions of stable page files to MIME types.
var PageAssetMimeTypes = map[string]string{
	".css":   "text/css; charset=utf-8",
	".txt":   "text/plain; charset=utf-8",
	".woff2": "font/woff2",
}

// ServerEndKind explains why the server process ends.
type ServerEndKind string

const (
	ServerEndStopped ServerEndKind = "stopped"
	ServerEndRestart ServerEndKind = "restart"
	ServerEndFailed  ServerEndKind = "failed"
)

// ServerEnd carries the server shutdown reason (upstream ServerEnd).
type ServerEnd struct {
	Kind  ServerEndKind
	Error error
}

// ServerErrorKind classifies background server errors (upstream ServerError).
type ServerErrorKind string

const (
	ServerErrorHost         ServerErrorKind = "host"
	ServerErrorHTTP         ServerErrorKind = "http"
	ServerErrorPlugins      ServerErrorKind = "plugins"
	ServerErrorPluginFailed ServerErrorKind = "plugin_failed"
	ServerErrorBase         ServerErrorKind = "base"
	ServerErrorApplyRecord  ServerErrorKind = "apply_record"
	ServerErrorApplyWaiting ServerErrorKind = "apply_waiting"
)

// ServerError represents a background error reported by the server.
type ServerError struct {
	Kind  ServerErrorKind
	Base  base.ServerBase
	Error error
	Text  string
}

// LinkRequest is the HTTP metadata passed to LinkOpened hooks.
type LinkRequest struct {
	Method  string
	Path    string
	Headers http.Header
}

// LinkOpenedHook is called when a link is accepted and returns an optional
// disposer run when the link closes.
type LinkOpenedHook func(req *LinkRequest, closeLink func()) (dispose func())

// SignedOutPageScript is one plugin's script run in the head when a page has
// no sign-in token.
type SignedOutPageScript struct {
	Source string
}

// ServerCommand is a command served over the server's local socket.
type ServerCommand struct {
	Name string
	Run  func(ctx context.Context, args any) (any, error)
}

// StartedWorker is returned by WorkerRunner.Start.
type StartedWorker struct {
	Link    link.Link
	Refused func()
}

// WorkerRunner is the server's worker runner interface (upstream WorkerRunner).
type WorkerRunner interface {
	Start(ctx context.Context, session base.SessionId) (StartedWorker, error)
	Stop(session base.SessionId) error
	Retry(session base.SessionId)
	PIDs() []int
	Reload(ctx context.Context) (RolloutStepResult, error)
}

// WorkerRunnerWrap wraps an inner WorkerRunner.
type WorkerRunnerWrap func(inner WorkerRunner) WorkerRunner

// HomeFolder resolves path through symlinks and verifies it is an existing
// directory (upstream homeFolder, apps/p4/src/server.ts:454-459).
func HomeFolder(path string) (base.FolderPath, error) {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(real)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("pig-roam: the home %s is no folder", path)
	}
	return base.FolderPath(real), nil
}

// ListenFailedError formats a listen failure on host:port, naming an in-use
// port explicitly (upstream listenFailed, apps/p4/src/server.ts:462-466).
func ListenFailedError(host string, port int, cause error) error {
	why := ""
	if isAddrInUse(cause) {
		why = "the port is in use"
	} else if cause != nil {
		why = cause.Error()
	}
	return fmt.Errorf("pig-roam: cannot listen on %s:%d: %s: %w", host, port, why, cause)
}

func isAddrInUse(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "address already in use") ||
		strings.Contains(msg, "eaddrinuse") ||
		strings.Contains(msg, "only one usage of each socket address")
}

// RunnerTableSource provides the current runner and wraps with change notification.
type RunnerTableSource interface {
	Current() (runner WorkerRunner, wrapsVersion uint64, wraps []WorkerRunnerWrap)
	Subscribe(notify func()) (unsubscribe func())
}

// UsedRunner composes the single active WorkerRunner with all WorkerRunnerWraps
// in plugin order (first innermost), caching the composition while runner and
// wraps are unchanged (upstream usedRunner, apps/p4/src/server.ts:495-541).
type UsedRunner struct {
	source RunnerTableSource

	mu           sync.Mutex
	lastRunner   WorkerRunner
	lastWrapsVer uint64
	composed     WorkerRunner
	hasComposed  bool
}

// NewUsedRunner creates a UsedRunner backed by source.
func NewUsedRunner(source RunnerTableSource) *UsedRunner {
	return &UsedRunner{source: source}
}

// Now returns the composed runner currently contributed, or nil while none is.
func (u *UsedRunner) Now(ctx context.Context) (WorkerRunner, error) {
	if ctx != nil && ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	runner, wrapsVer, wraps := u.source.Current()
	if runner == nil {
		return nil, nil
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if !u.hasComposed || u.lastRunner != runner || u.lastWrapsVer != wrapsVer {
		cur := runner
		for _, wrap := range wraps {
			if wrap != nil {
				cur = wrap(cur)
			}
		}
		u.lastRunner = runner
		u.lastWrapsVer = wrapsVer
		u.composed = cur
		u.hasComposed = true
	}
	return u.composed, nil
}

// Last returns the current composed runner, or the most recently composed one
// if no runner is currently contributed (e.g. during a runner plugin reload).
func (u *UsedRunner) Last(ctx context.Context) (WorkerRunner, error) {
	now, err := u.Now(ctx)
	if err != nil {
		return nil, err
	}
	if now != nil {
		return now, nil
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.composed, nil
}

// Next returns the current composed runner, or waits until one is contributed.
// Rejects immediately if ctx is already cancelled or cancels while waiting.
func (u *UsedRunner) Next(ctx context.Context) (WorkerRunner, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	for {
		r, err := u.Now(ctx)
		if err != nil {
			return nil, err
		}
		if r != nil {
			return r, nil
		}
		ch := make(chan struct{}, 1)
		unsub := u.source.Subscribe(func() {
			select {
			case ch <- struct{}{}:
			default:
			}
		})
		// Re-check after subscribing so we cannot miss a concurrent update.
		r, err = u.Now(ctx)
		if err != nil || r != nil {
			unsub()
			return r, err
		}
		select {
		case <-ch:
			unsub()
		case <-ctx.Done():
			unsub()
			return nil, context.Cause(ctx)
		}
	}
}

// StartWorker starts session's worker on the runner given by used, retrying on
// the next runner if a start fails because its runner was withdrawn/replaced
// (upstream startWorker, apps/p4/src/server.ts:475-489).
func StartWorker(ctx context.Context, used *UsedRunner, session base.SessionId) (StartedWorker, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	for {
		runner, err := used.Next(ctx)
		if err != nil {
			return StartedWorker{}, err
		}
		started, startErr := runner.Start(ctx, session)
		if startErr == nil {
			return started, nil
		}
		cur, nowErr := used.Now(ctx)
		if nowErr != nil {
			return StartedWorker{}, nowErr
		}
		if cur == runner {
			return StartedWorker{}, startErr
		}
	}
}

// ComposeWorkerRunners composes WorkerRunners: keeps the first runner in plugin
// order and reports every additional runner as a conflict
// (upstream apps/p4/src/server.ts:641-652).
func ComposeWorkerRunners(
	table registries.RegistryTable[WorkerRunner],
	report func(registries.RegistryConflict),
) WorkerRunner {
	if len(table) == 0 {
		return nil
	}
	first := table[0]
	for _, other := range table[1:] {
		if report != nil {
			report(registries.RegistryConflict{
				Message: "a second runner is contributed: contribute a wrap (WorkerRunnerWraps) instead",
				Plugins: []string{first.Plugin, other.Plugin},
			})
		}
	}
	return first.Value
}

// ComposeWorkerRunnerWraps extracts WorkerRunnerWraps in plugin order.
func ComposeWorkerRunnerWraps(table registries.RegistryTable[WorkerRunnerWrap]) []WorkerRunnerWrap {
	out := make([]WorkerRunnerWrap, len(table))
	for i, item := range table {
		out[i] = item.Value
	}
	return out
}

type linkDisposerEntry struct {
	plugin base.PluginPath
	end    func()
}

// ComposeLinkOpened composes LinkOpened hooks: each hook runs in isolation
// (panics are recovered and reported via reportErr as "p4: <plugin>'s link hook"),
// and the returned disposer is built apart from the open call so req is not
// retained while the link stays open (upstream apps/p4/src/server.ts:669-702).
func ComposeLinkOpened(
	table registries.RegistryTable[LinkOpenedHook],
	reportErr func(label string, err any),
) LinkOpenedHook {
	return func(req *LinkRequest, closeLink func()) func() {
		var ends []linkDisposerEntry
		for _, item := range table {
			plugin := base.PluginPath(item.Plugin)
			end := runIsolatedHook(plugin, reportErr, func() func() {
				if item.Value == nil {
					return nil
				}
				return item.Value(req, closeLink)
			})
			if end != nil {
				ends = append(ends, linkDisposerEntry{plugin: plugin, end: end})
			}
		}
		if len(ends) == 0 {
			return nil
		}
		return linkDisposerOf(ends, reportErr)
	}
}

func linkDisposerOf(ends []linkDisposerEntry, reportErr func(label string, err any)) func() {
	return func() {
		for _, e := range ends {
			runIsolatedHook(e.plugin, reportErr, func() func() {
				e.end()
				return nil
			})
		}
	}
}

func runIsolatedHook(plugin base.PluginPath, reportErr func(label string, err any), fn func() func()) (res func()) {
	defer func() {
		if r := recover(); r != nil {
			if reportErr != nil {
				reportErr(fmt.Sprintf("pig-roam: %s's link hook", plugin), r)
			}
			res = nil
		}
	}()
	return fn()
}

// ComposeServerCommands composes ServerCommands by command name: the first
// command by plugin name wins and duplicates are reported via report
// (upstream apps/p4/src/server.ts:656-661).
func ComposeServerCommands(
	table registries.RegistryTable[ServerCommand],
	report func(registries.RegistryConflict),
) map[string]ServerCommand {
	keyed := registries.KeyedEntries(table, func(cmd ServerCommand) []registries.RecordEntry[ServerCommand] {
		return []registries.RecordEntry[ServerCommand]{{Key: cmd.Name, Value: cmd}}
	}, report)
	out := make(map[string]ServerCommand, keyed.Len())
	for k, item := range keyed.All() {
		out[k] = item.Value
	}
	return out
}

// ComposeSignedOutPageScripts composes SignedOutPageScripts into the inline
// head script body (upstream apps/p4/src/server.ts:655).
func ComposeSignedOutPageScripts(table registries.RegistryTable[SignedOutPageScript]) string {
	scripts := make([]SignedOutPageScript, len(table))
	for i, item := range table {
		scripts[i] = item.Value
	}
	return SignedOutHead(scripts)
}

// SignedOutHead builds the page's first inline <script> body that reads
// localStorage once, sets data-p4-signed-out when absent, and appends each
// plugin script as an independent <script nonce=...> element with every `<`
// escaped as \u003c so no HTML tag can close or break the element
// (upstream apps/p4/src/server.ts:754-768).
func SignedOutHead(scripts []SignedOutPageScript) string {
	texts := make([]string, len(scripts))
	for i, s := range scripts {
		b, _ := json.Marshal(s.Source)
		// json.Marshal already escapes < as \u003c in Go; enforce explicitly too.
		texts[i] = strings.ReplaceAll(string(b), "<", `\u003c`)
	}
	storageJSON, _ := json.Marshal(SignInStorage)
	attrJSON, _ := json.Marshal(HeadSignedOut)
	lines := []string{
		fmt.Sprintf("if (localStorage.getItem(%s) === null) {", string(storageJSON)),
		fmt.Sprintf(`document.documentElement.setAttribute(%s, "");`, string(attrJSON)),
		"const nonce = document.currentScript.nonce;",
		fmt.Sprintf("for (const text of [%s]) {", strings.Join(texts, ", ")),
		`const script = document.createElement("script");`,
		"script.nonce = nonce;",
		"script.text = text;",
		"document.head.append(script);",
		"}",
		"}",
	}
	return strings.Join(lines, "\n")
}

// PageHTML builds the complete HTML shell of a p4 page
// (upstream apps/p4/src/server.ts:726-742).
func PageHTML(nonce, pageScriptsHTML, signedOut string) string {
	lines := make([]string, 0, 12+len(InstallableHead)+len(PageStylesheets))
	lines = append(lines,
		"<!doctype html>",
		`<html lang="en">`,
		"<head>",
		`<meta charset="utf-8">`,
		`<meta name="viewport" content="width=device-width, initial-scale=1, interactive-widget=resizes-content">`,
		"<title>PiG Roam</title>",
		fmt.Sprintf(`<script nonce="%s">%s</script>`, nonce, signedOut),
	)
	lines = append(lines, InstallableHead...)
	for _, href := range PageStylesheets {
		lines = append(lines, fmt.Sprintf(`<link rel="stylesheet" href="%s">`, href))
	}
	lines = append(lines,
		pageScriptsHTML,
		"</head>",
		`<body><div id="root"></div></body>`,
		"</html>",
	)
	return strings.Join(lines, "\n")
}

// HandleLinkOpened enforces sign-in tracking before running LinkOpened hooks
// (upstream apps/p4/src/server.ts:249-268): a person principal without a SignIn
// id is closed immediately; otherwise the link is recorded in signInLinks first,
// then linkOpened runs, and both disposers are combined.
func HandleLinkOpened(
	principal P4Principal,
	signInLinks *base.SignInLinks,
	linkOpened LinkOpenedHook,
	req *LinkRequest,
	closeLink func(),
) func() {
	var dropped func()
	if principal.Kind == PrincipalKindPerson {
		if principal.SignIn == "" {
			if closeLink != nil {
				closeLink()
			}
			return nil
		}
		if signInLinks != nil {
			dropped = signInLinks.Record(principal.SignIn, closeLink)
		}
	}
	var end func()
	if linkOpened != nil {
		end = linkOpened(req, closeLink)
	}
	if dropped == nil {
		return end
	}
	return func() {
		dropped()
		if end != nil {
			end()
		}
	}
}

// RouteAdmission is the outcome of AdmitRoute.
type RouteAdmission struct {
	Allowed bool
	Reason  string
}

// AdmitRoute enforces the session worker route admission rule
// (upstream admitRoute, apps/p4/src/server.ts:711-718):
//   - Server principal: always allowed.
//   - Worker principal: always denied ("a worker reaches no other session's worker").
//   - Person principal: allowed iff checkAccess(session, callerKey) returns true,
//     else denied ("no access to this session").
func AdmitRoute(
	principal P4Principal,
	session base.SessionId,
	checkAccess func(session base.SessionId, caller base.CallerKey) bool,
) RouteAdmission {
	switch principal.Kind {
	case PrincipalKindServer:
		return RouteAdmission{Allowed: true}
	case PrincipalKindWorker:
		return RouteAdmission{Allowed: false, Reason: "a worker reaches no other session's worker"}
	case PrincipalKindPerson:
		ck, err := CallerKey(principal)
		if err != nil || checkAccess == nil || !checkAccess(session, ck) {
			return RouteAdmission{Allowed: false, Reason: "no access to this session"}
		}
		return RouteAdmission{Allowed: true}
	default:
		return RouteAdmission{Allowed: false, Reason: "no access to this session"}
	}
}

// CloseAll runs closers in reverse (LIFO) order, running every closer even if
// earlier ones return errors, and returns a joined error if any failed
// (upstream closeAll, apps/p4/src/server.ts:567-577).
func CloseAll(ctx context.Context, closers []func(context.Context) error) error {
	var failed []error
	for i := len(closers) - 1; i >= 0; i-- {
		if closers[i] == nil {
			continue
		}
		if err := closers[i](ctx); err != nil {
			failed = append(failed, err)
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("pig-roam: the server's close failed: %w", errors.Join(failed...))
	}
	return nil
}

// SocketStatusState holds the server's current lifecycle status for local-socket answers.
type SocketStatusState struct {
	Kind      string       // "starting" | "running"
	Port      int          // set when Kind == "running"
	Version   string       // set when Kind == "running"
	StartedAt base.EpochMs // set when Kind == "running"
}

// SocketAnswering holds the server state queried by AnswerSocket
// (upstream Answering, apps/p4/src/server.ts:584-592).
type SocketAnswering struct {
	mu       sync.RWMutex
	Status   SocketStatusState
	PID      int
	Ready    bool
	Commands func(ctx context.Context) (map[string]ServerCommand, error)
	Runner   *UsedRunner
	Applying func() any // returns current applying wait info or nil
}

// SetRunning transitions answering to the running state.
func (a *SocketAnswering) SetRunning(port int, version string, startedAt base.EpochMs) {
	a.mu.Lock()
	a.Status = SocketStatusState{
		Kind:      "running",
		Port:      port,
		Version:   version,
		StartedAt: startedAt,
	}
	a.Ready = true
	a.mu.Unlock()
}

// AnswerSocket handles one local-socket request (upstream answer,
// apps/p4/src/server.ts:595-617).
func AnswerSocket(ctx context.Context, req map[string]any, answering *SocketAnswering) (map[string]any, error) {
	answering.mu.RLock()
	st := answering.Status
	pid := answering.PID
	ready := answering.Ready
	cmdsFn := answering.Commands
	runner := answering.Runner
	applyingFn := answering.Applying
	answering.mu.RUnlock()

	if pid == 0 {
		pid = os.Getpid()
	}

	buildStatus := func() map[string]any {
		workers := []int{}
		if runner != nil {
			if last, err := runner.Last(ctx); err == nil && last != nil {
				if pids := last.PIDs(); pids != nil {
					workers = pids
				}
			}
		}
		if st.Kind != "running" {
			return map[string]any{
				"kind":    "starting",
				"pid":     pid,
				"workers": workers,
			}
		}
		var applying any
		if applyingFn != nil {
			applying = applyingFn()
		}
		return map[string]any{
			"kind":      "running",
			"port":      st.Port,
			"version":   st.Version,
			"startedAt": st.StartedAt,
			"pid":       pid,
			"workers":   workers,
			"applying":  applying,
		}
	}

	if req == nil {
		return map[string]any{"kind": "invalid"}, nil
	}
	kind, _ := req["kind"].(string)
	if kind == "status" {
		return buildStatus(), nil
	}
	name, hasName := req["name"].(string)
	if kind != "command" || !hasName {
		return map[string]any{"kind": "invalid"}, nil
	}
	if !ready || cmdsFn == nil {
		return buildStatus(), nil
	}
	cmds, err := cmdsFn(ctx)
	if err != nil {
		return nil, err
	}
	cmd, ok := cmds[name]
	if !ok {
		return map[string]any{"kind": "unknown", "name": name}, nil
	}
	val, err := cmd.Run(ctx, req["args"])
	if err != nil {
		return nil, err
	}
	return map[string]any{"kind": "answer", "value": val}, nil
}

// LoadPageAssets reads the installable files, Elanor's Niphra fonts (excluding
// DepartureMono and any non-niphra files), and the Pi brand's tokens.css
// (upstream pageAssets, apps/p4/src/server.ts:804-824).
func LoadPageAssets(publicDir, elanorFontsDir, tokensCSSPath string) (map[string]PageAsset, error) {
	assets, err := InstallableFiles(publicDir)
	if err != nil {
		return nil, err
	}
	serveFile := func(urlPath, fsPath, mimeOverride string) error {
		data, err := os.ReadFile(fsPath)
		if err != nil {
			return fmt.Errorf("pig-roam: read page asset %s: %w", urlPath, err)
		}
		mime := mimeOverride
		if mime == "" {
			if m, ok := PageAssetMimeTypes[strings.ToLower(filepath.Ext(fsPath))]; ok {
				mime = m
			} else {
				mime = "application/octet-stream"
			}
		}
		assets[urlPath] = PageAsset{
			Mime:         mime,
			Bytes:        data,
			CacheControl: ADay,
			Disposition:  DispositionInline,
		}
		return nil
	}

	files := []string{"niphra-sans.css", "niphra-serif.css", "niphra-mono.css"}
	for _, sub := range []string{"files", "licenses"} {
		entries, err := os.ReadDir(filepath.Join(elanorFontsDir, sub))
		if err != nil {
			return nil, fmt.Errorf("pig-roam: read elanor %s: %w", sub, err)
		}
		for _, entry := range entries {
			if strings.HasPrefix(strings.ToLower(entry.Name()), "niphra") {
				files = append(files, sub+"/"+entry.Name())
			}
		}
	}
	for _, rel := range files {
		if err := serveFile("/fonts/elanor/"+rel, filepath.Join(elanorFontsDir, filepath.FromSlash(rel)), ""); err != nil {
			return nil, err
		}
	}
	if err := serveFile("/tokens.css", tokensCSSPath, PageAssetMimeTypes[".css"]); err != nil {
		return nil, err
	}
	return assets, nil
}

// AssetRouteSpec describes one public GET asset route (upstream assetRoutes).
type AssetRouteSpec struct {
	Route        string
	Public       bool
	Mime         string
	Size         int
	Inline       bool
	CacheControl string
	Read         func(offset, length int) []byte
}

// AssetRoutes builds public GET route specs for every entry in assets
// (upstream assetRoutes, apps/p4/src/server.ts:837-853).
func AssetRoutes(assets map[string]PageAsset) map[string]AssetRouteSpec {
	routes := make(map[string]AssetRouteSpec, len(assets))
	for urlPath, asset := range assets {
		data := slices.Clone(asset.Bytes)
		routeKey := "GET " + urlPath
		routes[routeKey] = AssetRouteSpec{
			Route:        routeKey,
			Public:       true,
			Mime:         asset.Mime,
			Size:         len(data),
			Inline:       asset.Disposition == DispositionInline,
			CacheControl: asset.CacheControl,
			Read: func(offset, length int) []byte {
				if offset < 0 {
					offset = 0
				}
				if offset >= len(data) {
					return []byte{}
				}
				end := offset + length
				if end > len(data) {
					end = len(data)
				}
				return data[offset:end]
			},
		}
	}
	return routes
}

// SignedInRouteSpec returns the route descriptor for GET /_p4/signed-in
// (upstream SIGNED_IN, apps/p4/src/server.ts:626-630): requires authentication
// (Public: false) and answers JSON null when authenticated.
func SignedInRouteSpec() (route string, public bool, handler func() (any, error)) {
	return "GET " + SignedInPath, false, func() (any, error) {
		return nil, nil
	}
}
