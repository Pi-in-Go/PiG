package surfaces

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode/utf16"

	"github.com/Pi-in-Go/PiG/chord/next/host"
	next "github.com/Pi-in-Go/PiG/chord/next/surfaces"
	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins"
	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins/model"
)

// Ports packages/chord/src/node/surfaces/published.ts (ERNDL-1294). A client kind's published scripts (slice 11 §1,
// decisions "Slice 11, P3" and "P5"): what the server serves of the kind's plugins, as files under the surface's
// prefix, and the set its scripts object shows. A plugin's files are encoded once, when it is first published, and
// shared by every set showing it; the files of the last few sets stay served for clients that still load them.

// Publication is what a publication changed: the plugins added, changed and removed against the set before, and those
// that failed.
type Publication struct {
	Plugins host.PluginChanges
	Failed  []host.PluginFailure
}

// keptSets is how many sets' files stay served: the current one and the few before it, for clients loading them meanwhile.
const keptSets = 4

type publishedFile struct {
	path string
	file *ServedFile
}

// published is one plugin's published script: its plugin and digest, its file (the registered script, its source map
// inline), its text for the combined file (without the source map) and how many lines that is, where its build's output
// starts on its first line, its stylesheet and assets (kept with the script: a plugin whose next build fails keeps all
// of them). Made once per digest and stylesheet.
type published struct {
	plugin   string
	digest   string
	css      string
	hasCSS   bool
	script   publishedFile
	combined string
	lines    int
	shift    int
	style    *publishedFile
	assets   []publishedFile

	parseOnce    sync.Once
	parsedMap    *parsedSourceMap
	parsedStarts []int
}

func (p *published) parsed() (*parsedSourceMap, []int) {
	p.parseOnce.Do(func() {
		p.parsedMap = mapOf(string(p.script.file.Bytes))
		p.parsedStarts = lineStarts(p.combined)
	})
	return p.parsedMap, p.parsedStarts
}

// keptSet is a kept set: its files by path, its plugins' scripts by their files' paths, and its combined file's path
// with the line each plugin's part starts at (from 0), in the file's order.
type keptSet struct {
	files        map[string]*ServedFile
	scripts      map[string]*published
	combinedPath string
	parts        []combinedPart
}

// combinedPart is a plugin's part of a combined file: the line it starts at (from 0), and its script.
type combinedPart struct {
	from      int
	published *published
}

// sourceMap is a script's inline source map comment.
var sourceMap = regexp.MustCompile(`\n//# sourceMappingURL=data:[^\n]*`)

// PublishedScripts is a client kind's published scripts.
type PublishedScripts struct {
	prefix string
	base   string

	mu sync.Mutex
	// current is the published script of each plugin now, names in order.
	current map[string]*published
	names   []string
	set     next.ScriptSet
	hasSet  bool
	// sets are the last keptSets sets, newest last.
	sets []keptSet
}

// NewPublishedScripts is the published scripts of a surface under prefix, for the base bundle base.
func NewPublishedScripts(prefix, base string) *PublishedScripts {
	return &PublishedScripts{prefix: prefix, base: base, current: map[string]*published{}}
}

// Set is the set published now (after the first Publish).
func (p *PublishedScripts) Set() next.ScriptSet {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.set
}

// File is a published file by its path, from the last few sets (nil: none).
func (p *PublishedScripts) File(path string) *ServedFile {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, set := range slices.Backward(p.sets) {
		if found, ok := set.files[path]; ok {
			return found
		}
	}
	return nil
}

// PagePosition is where position line:column (from 1, as a page's stack names them) of the file at rawURL (a kept set's
// plugin script or combined file, its URL as the page loaded it) is in its plugin's sources; fn, the frame's function
// as the stack names it, is named by the map too. Returns false for a file of no kept set, a line past every part, or a
// position the map covers with no source.
func (p *PublishedScripts) PagePosition(rawURL string, line, column int, fn string) (PagePosition, bool) {
	path := urlPath(rawURL)
	p.mu.Lock()
	sets := slices.Clone(p.sets)
	p.mu.Unlock()
	for _, set := range slices.Backward(sets) {
		if script, ok := set.scripts[path]; ok {
			return pagePositionOf(script, line-1, column-1, fn)
		}
		if set.combinedPath != path {
			continue
		}
		part, ok := partAt(set.parts, line-1)
		if !ok {
			return PagePosition{}, false
		}
		return pagePositionOf(part.published, line-1-part.from, column-1, fn)
	}
	return PagePosition{}, false
}

func urlPath(raw string) string {
	if parsed, err := url.Parse(raw); err == nil && parsed.Path != "" {
		return parsed.Path
	}
	if cut, _, ok := strings.Cut(raw, "?"); ok {
		raw = cut
	}
	if cut, _, ok := strings.Cut(raw, "#"); ok {
		raw = cut
	}
	return raw
}

// Publish takes scripts (the kind's complete set) as the current one: a failed build keeps its plugin's last script.
// One new set when any plugin's script or stylesheet changed (its files kept with the last few sets'), else the
// current set stays. Returns what changed against the set before.
func (p *PublishedScripts) Publish(scripts []plugins.PluginScript) Publication {
	p.mu.Lock()
	defer p.mu.Unlock()

	ordered := slices.Clone(scripts)
	slices.SortFunc(ordered, func(a, b plugins.PluginScript) int { return compareUTF16(a.Plugin.Name, b.Plugin.Name) })

	failed := []host.PluginFailure{}
	nextMap := make(map[string]*published, len(ordered))
	nextNames := make([]string, 0, len(ordered))
	for _, item := range ordered {
		name := item.Plugin.Name
		kept := p.current[name]
		if item.Built.Kind == model.BuiltFacetScript {
			css := ""
			hasCSS := item.Built.CSS != nil
			if hasCSS {
				css = item.Built.CSS.Text
			}
			if kept != nil && kept.digest == item.Built.Digest && kept.hasCSS == hasCSS && kept.css == css {
				nextMap[name] = kept
			} else {
				nextMap[name] = p.makePublished(name, item.Built.Digest, item.Built.Source, css, hasCSS, item.Built.Assets)
			}
			nextNames = append(nextNames, name)
			continue
		}
		failed = append(failed, host.PluginFailure{Plugin: name, Error: &buildFailureError{text: strings.Join(item.Built.Errors, "\n")}})
		if kept != nil {
			nextMap[name] = kept
			nextNames = append(nextNames, name)
		}
	}

	before := p.current
	pluginsDiff := host.PluginChanges{Added: []string{}, Changed: []string{}, Removed: []string{}}
	for _, name := range nextNames {
		old, existed := before[name]
		if !existed {
			pluginsDiff.Added = append(pluginsDiff.Added, name)
		} else if old != nextMap[name] {
			pluginsDiff.Changed = append(pluginsDiff.Changed, name)
		}
	}
	for _, name := range p.names {
		if _, ok := nextMap[name]; !ok {
			pluginsDiff.Removed = append(pluginsDiff.Removed, name)
		}
	}
	changed := len(pluginsDiff.Added)+len(pluginsDiff.Changed)+len(pluginsDiff.Removed) > 0
	if p.hasSet && !changed {
		return Publication{Plugins: pluginsDiff, Failed: failed}
	}

	combined := p.combinedFile(nextNames, nextMap)
	p.current = nextMap
	p.names = nextNames
	p.sets = append(p.sets, makeKeptSet(nextNames, nextMap, combined))
	if len(p.sets) > keptSets {
		p.sets = p.sets[1:]
	}
	entries := make([]next.ScriptEntry, 0, len(nextNames))
	for _, name := range nextNames {
		each := nextMap[name]
		entry := next.ScriptEntry{Name: name, Digest: each.digest, URL: each.script.path}
		if each.style != nil {
			cssURL := each.style.path
			entry.CSS = &cssURL
		}
		entries = append(entries, entry)
	}
	p.set = next.ScriptSet{Base: p.base, Combined: combined.path, Plugins: entries}
	p.hasSet = true
	return Publication{Plugins: pluginsDiff, Failed: failed}
}

func (p *PublishedScripts) makePublished(plugin, digest, source, css string, hasCSS bool, assets []model.Asset) *published {
	text := next.RegisteredSource(plugin, digest, source)
	stem := p.prefix + "plugin/" + strings.ReplaceAll(plugin, "/", "~") + "." + digest
	script := publishedFile{
		path: stem + ".js",
		file: &ServedFile{Mime: JavaScript, Bytes: []byte(text)},
	}
	var style *publishedFile
	if hasCSS {
		sum := sha256.Sum256([]byte(css))
		style = &publishedFile{
			path: stem + "." + hex.EncodeToString(sum[:])[:16] + ".css", //portlint:allow utf16units hex.EncodeToString output is pure ASCII
			file: &ServedFile{Mime: CSS, Bytes: []byte(css)},
		}
	}
	files := make([]publishedFile, len(assets))
	for i, asset := range assets {
		files[i] = publishedFile{
			path: p.prefix + "assets/" + asset.Name,
			file: &ServedFile{Mime: MimeOf(asset.Name), Bytes: asset.Bytes},
		}
	}
	combined := sourceMap.ReplaceAllString(text, "")
	return &published{
		plugin:   plugin,
		digest:   digest,
		css:      css,
		hasCSS:   hasCSS,
		script:   script,
		combined: combined,
		lines:    strings.Count(combined, "\n"),
		shift:    strings.Index(text, source),
		style:    style,
		assets:   files,
	}
}

func (p *PublishedScripts) combinedFile(names []string, scripts map[string]*published) publishedFile {
	var b strings.Builder
	for _, name := range names {
		b.WriteString(scripts[name].combined)
	}
	body := b.String()
	sum := sha256.Sum256([]byte(body))
	return publishedFile{
		path: p.prefix + "plugins." + hex.EncodeToString(sum[:])[:16] + ".js", //portlint:allow utf16units hex.EncodeToString output is pure ASCII
		file: &ServedFile{Mime: JavaScript, Bytes: []byte(body)},
	}
}

func makeKeptSet(names []string, scripts map[string]*published, combined publishedFile) keptSet {
	files := make(map[string]*ServedFile, len(names)*2+1)
	byPath := make(map[string]*published, len(names))
	parts := make([]combinedPart, 0, len(names))
	from := 0
	for _, name := range names {
		each := scripts[name]
		files[each.script.path] = each.script.file
		byPath[each.script.path] = each
		if each.style != nil {
			files[each.style.path] = each.style.file
		}
		for _, asset := range each.assets {
			files[asset.path] = asset.file
		}
		parts = append(parts, combinedPart{from: from, published: each})
		from += each.lines
	}
	files[combined.path] = combined.file
	return keptSet{files: files, scripts: byPath, combinedPath: combined.path, parts: parts}
}

func partAt(parts []combinedPart, line int) (combinedPart, bool) {
	low, high := 0, len(parts)-1
	if high < 0 || line < 0 {
		return combinedPart{}, false
	}
	for low < high {
		middle := (low + high + 1) >> 1
		if parts[middle].from <= line {
			low = middle
		} else {
			high = middle - 1
		}
	}
	part := parts[low]
	if line < part.from+part.published.lines {
		return part, true
	}
	return combinedPart{}, false
}

type buildFailureError struct{ text string }

func (e *buildFailureError) Error() string { return e.text }

func sameScriptSet(a, b next.ScriptSet) bool {
	if a.Base != b.Base || a.Combined != b.Combined || len(a.Plugins) != len(b.Plugins) {
		return false
	}
	for i := range a.Plugins {
		if a.Plugins[i].Name != b.Plugins[i].Name || a.Plugins[i].Digest != b.Plugins[i].Digest || a.Plugins[i].URL != b.Plugins[i].URL {
			return false
		}
		if (a.Plugins[i].CSS == nil) != (b.Plugins[i].CSS == nil) {
			return false
		}
		if a.Plugins[i].CSS != nil && *a.Plugins[i].CSS != *b.Plugins[i].CSS {
			return false
		}
	}
	return true
}

func compareUTF16(a, b string) int {
	ua, ub := utf16.Encode([]rune(a)), utf16.Encode([]rune(b))
	for i := range min(len(ua), len(ub)) {
		if ua[i] != ub[i] {
			if ua[i] < ub[i] {
				return -1
			}
			return 1
		}
	}
	if len(ua) < len(ub) {
		return -1
	}
	if len(ua) > len(ub) {
		return 1
	}
	return 0
}
