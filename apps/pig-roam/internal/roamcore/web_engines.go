// This file ports upstream apps/p4/src/web/engines.ts: lazy Markdown engines
// for formulas (KaTeX), diagrams (Pele), and syntax highlighting (Shiki using
// the JS regex engine under strict CSP). Diagram fences
// ("mermaid", "mmd") bypass syntax highlighting without loading Shiki, and any
// failed lazy engine load resets so the next call retries cleanly.
package roamcore

import (
	"context"
	"strings"
	"sync"
)

// DiagramSources is the set of lowercase code-fence languages rendered as
// diagrams rather than syntax-highlighted (upstream DIAGRAM_SOURCES).
var DiagramSources = map[string]struct{}{
	"mermaid": {},
	"mmd":     {},
}

// IsDiagramSource reports whether language (case-insensitive) is a diagram fence.
func IsDiagramSource(language string) bool {
	_, ok := DiagramSources[strings.ToLower(language)]
	return ok
}

// MathRenderer renders a TeX formula.
type MathRenderer func(ctx context.Context, tex string, displayMode bool) (string, error)

// DiagramRenderer draws a diagram source (e.g. Mermaid) into SVG/markup.
type DiagramRenderer func(ctx context.Context, source string) (string, error)

// HighlightToken is one styled span from syntax highlighting.
type HighlightToken struct {
	Content string
	Color   string
}

// HighlightResult is the tokenized output of highlighting a code block.
type HighlightResult struct {
	Language string
	Lines    [][]HighlightToken
}

// CodeHighlighter highlights code for a lowercase language name.
type CodeHighlighter func(ctx context.Context, code, language string) (*HighlightResult, error)

// MarkdownEngineLoaders supplies the lazy loaders for each Markdown engine.
type MarkdownEngineLoaders struct {
	LoadMath        func(ctx context.Context) (MathRenderer, error)
	LoadDiagram     func(ctx context.Context) (DiagramRenderer, error)
	LoadHighlighter func(ctx context.Context) (CodeHighlighter, error)
}

type lazyEngine[T any] struct {
	load func(ctx context.Context) (T, error)

	mu     sync.Mutex
	ready  bool
	value  T
	flight *engineFlight[T]
}

type engineFlight[T any] struct {
	done chan struct{}
	val  T
	err  error
}

func newLazyEngine[T any](load func(ctx context.Context) (T, error)) *lazyEngine[T] {
	return &lazyEngine[T]{load: load}
}

func (l *lazyEngine[T]) get(ctx context.Context) (T, error) {
	var zero T
	if l.load == nil {
		return zero, nil
	}
	l.mu.Lock()
	if l.ready {
		v := l.value
		l.mu.Unlock()
		return v, nil
	}
	if l.flight != nil {
		f := l.flight
		l.mu.Unlock()
		select {
		case <-f.done:
			return f.val, f.err
		case <-ctx.Done():
			return zero, context.Cause(ctx)
		}
	}
	f := &engineFlight[T]{done: make(chan struct{})}
	l.flight = f
	l.mu.Unlock()

	val, err := l.load(ctx)

	l.mu.Lock()
	f.val = val
	f.err = err
	if err == nil {
		l.ready = true
		l.value = val
	}
	// On error, clear flight without marking ready so the next call retries
	// (upstream engines.ts:21-24).
	l.flight = nil
	close(f.done)
	l.mu.Unlock()

	return val, err
}

// MarkdownEngines provides lazy, retry-on-failure math, diagram, and code
// highlighting engines (upstream markdownEngines, apps/p4/src/web/engines.ts:11-28).
type MarkdownEngines struct {
	math        *lazyEngine[MathRenderer]
	diagram     *lazyEngine[DiagramRenderer]
	highlighter *lazyEngine[CodeHighlighter]
}

// NewMarkdownEngines constructs lazy MarkdownEngines backed by loaders.
func NewMarkdownEngines(loaders MarkdownEngineLoaders) *MarkdownEngines {
	return &MarkdownEngines{
		math:        newLazyEngine(loaders.LoadMath),
		diagram:     newLazyEngine(loaders.LoadDiagram),
		highlighter: newLazyEngine(loaders.LoadHighlighter),
	}
}

// RenderMath lazily loads the math engine and renders tex.
func (m *MarkdownEngines) RenderMath(ctx context.Context, tex string, displayMode bool) (string, error) {
	fn, err := m.math.get(ctx)
	if err != nil || fn == nil {
		return "", err
	}
	return fn(ctx, tex, displayMode)
}

// RenderDiagram lazily loads the diagram engine and draws source.
func (m *MarkdownEngines) RenderDiagram(ctx context.Context, source string) (string, error) {
	fn, err := m.diagram.get(ctx)
	if err != nil || fn == nil {
		return "", err
	}
	return fn(ctx, source)
}

// Highlight lowercases language, returns (nil, nil) for diagram fences
// ("mermaid", "mmd") without loading the highlighter, and otherwise lazily
// loads the code highlighter and highlights code.
func (m *MarkdownEngines) Highlight(ctx context.Context, code, language string) (*HighlightResult, error) {
	name := strings.ToLower(language)
	if IsDiagramSource(name) {
		return nil, nil
	}
	fn, err := m.highlighter.get(ctx)
	if err != nil || fn == nil {
		return nil, err
	}
	return fn(ctx, code, name)
}
