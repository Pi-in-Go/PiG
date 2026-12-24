package hostbridge

import (
	"math"
	"strconv"
	"strings"
)

// SafeAreaProperty binds one `:root` CSS custom property name to its numeric extractor in Values
// and optional custom CSS string formatter.
// Upstream: apps/p4/plugins/host-bridge/safe-areas.ts (`PROPERTIES`).
type SafeAreaProperty struct {
	Name   string
	Value  func(Values) float64
	Format func(Values) string
}

// TitlebarAreaWidthCSS formats `--titlebar-area-width`, using `calc(100vw - <x>px - <insetRight>px)`
// when TitlebarAreaInsetRight is provided (ERNDL-1209 / ERNDL-1474) so window resizes do not
// require per-frame host updates.
// Upstream: apps/p4/plugins/host-bridge/safe-areas.ts (`titlebarAreaWidth`).
func TitlebarAreaWidthCSS(v Values) string {
	if v.TitlebarAreaInsetRight != nil {
		return "calc(100vw - " + FormatPixels(v.TitlebarArea.X) + " - " + FormatPixels(*v.TitlebarAreaInsetRight) + ")"
	}
	return FormatPixels(v.TitlebarArea.Width)
}

// SafeAreaProperties lists the eight CSS custom properties applied to `:root`, named after the
// CSS environment variables they stand in for (`--safe-area-inset-*`, `--titlebar-area-*`).
// Upstream: apps/p4/plugins/host-bridge/safe-areas.ts (`PROPERTIES`).
var SafeAreaProperties = []SafeAreaProperty{
	{Name: "--safe-area-inset-top", Value: func(v Values) float64 { return v.Insets.Top }},
	{Name: "--safe-area-inset-right", Value: func(v Values) float64 { return v.Insets.Right }},
	{Name: "--safe-area-inset-bottom", Value: func(v Values) float64 { return v.Insets.Bottom }},
	{Name: "--safe-area-inset-left", Value: func(v Values) float64 { return v.Insets.Left }},
	{Name: "--titlebar-area-x", Value: func(v Values) float64 { return v.TitlebarArea.X }},
	{Name: "--titlebar-area-y", Value: func(v Values) float64 { return v.TitlebarArea.Y }},
	{Name: "--titlebar-area-width", Value: func(v Values) float64 { return v.TitlebarArea.Width }, Format: TitlebarAreaWidthCSS},
	{Name: "--titlebar-area-height", Value: func(v Values) float64 { return v.TitlebarArea.Height }},
}

// StyleTarget models CSSStyleDeclaration (`document.documentElement.style`) for setting and
// removing custom properties.
type StyleTarget interface {
	SetProperty(name, value string)
	RemoveProperty(name string)
}

// CSSStyleMap is an in-memory StyleTarget implementation that tracks `:root` custom properties.
type CSSStyleMap struct {
	props map[string]string
}

// NewCSSStyleMap creates an empty CSSStyleMap.
func NewCSSStyleMap() *CSSStyleMap {
	return &CSSStyleMap{props: make(map[string]string)}
}

// SetProperty sets a CSS custom property value.
func (m *CSSStyleMap) SetProperty(name, value string) {
	if m.props == nil {
		m.props = make(map[string]string)
	}
	m.props[name] = value
}

// RemoveProperty deletes a CSS custom property.
func (m *CSSStyleMap) RemoveProperty(name string) {
	delete(m.props, name)
}

// GetPropertyValue returns the stored value for name, or empty string when unset.
func (m *CSSStyleMap) GetPropertyValue(name string) string {
	return m.props[name]
}

// Snapshot returns a copy of all currently set properties.
func (m *CSSStyleMap) Snapshot() map[string]string {
	out := make(map[string]string, len(m.props))
	for k, v := range m.props {
		out[k] = v
	}
	return out
}

// FormatPixels formats a CSS pixel length the same way JS `${n}px` does.
func FormatPixels(v float64) string {
	if v == 0 {
		return "0px"
	}
	return strconv.FormatFloat(v, 'f', -1, 64) + "px"
}

func formatSafeAreaProperty(prop SafeAreaProperty, values Values) string {
	if prop.Format != nil {
		return prop.Format(values)
	}
	return FormatPixels(prop.Value(values))
}

// ApplySafeAreas writes all eight safe-area and titlebar-area custom properties for values to target.
// Upstream: apps/p4/plugins/host-bridge/safe-areas.ts (`applySafeAreas`).
func ApplySafeAreas(target StyleTarget, values Values) {
	for _, prop := range SafeAreaProperties {
		target.SetProperty(prop.Name, formatSafeAreaProperty(prop, values))
	}
}

// RemoveSafeAreas removes all eight safe-area and titlebar-area custom properties from target.
// Upstream: apps/p4/plugins/host-bridge/safe-areas.ts (`removeSafeAreas`).
func RemoveSafeAreas(target StyleTarget) {
	for _, prop := range SafeAreaProperties {
		target.RemoveProperty(prop.Name)
	}
}

// FormatSafeAreaCSS returns a map of all eight safe-area custom property names to their CSS values.
func FormatSafeAreaCSS(values Values) map[string]string {
	out := make(map[string]string, len(SafeAreaProperties))
	for _, prop := range SafeAreaProperties {
		out[prop.Name] = formatSafeAreaProperty(prop, values)
	}
	return out
}

// Default desktop window-control dimensions for ERNDL-1209 titlebar area computation.
const (
	DefaultDesktopTitlebarHeight = 42.0
	DefaultMacOSTitlebarLeft     = 78.0
	DefaultMacOSControlsLeft     = 14.0
	DefaultMacOSControlsWidth    = 56.0
	DefaultMacOSControlsHeight   = 14.0
	DefaultWindowsCaptionWidth   = 138.0
)

// TitlebarMetrics captures native window-control geometry emitted by MyGo (`mygo:title-bar`).
type TitlebarMetrics struct {
	Height        float64
	Left          float64
	Right         float64
	Bottom        float64
	ControlsLeft  float64
	ControlsRight float64
	ViewportWidth float64
	FullScreen    bool
}

func clampSafeAreaLength(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0
	}
	if v > MaxLength {
		return MaxLength
	}
	return v
}

// ValuesFromTitlebarMetrics converts native MyGo titlebar metrics into ERNDL-1209 Values
// with `--titlebar-area-*`, `titlebarAreaInsetRight`, safe-area insets, and host control regions.
// The window's controls narrow only the titlebar area: content below it reaches both side edges, so
// the left and right insets stay zero.
func ValuesFromTitlebarMetrics(m TitlebarMetrics) Values {
	vw := clampSafeAreaLength(m.ViewportWidth)
	if m.FullScreen {
		zero := 0.0
		return Values{
			TitlebarArea: Rect{
				X:      0,
				Y:      0,
				Width:  vw,
				Height: 0,
			},
			TitlebarAreaInsetRight: &zero,
			Regions:                []Region{}, // never null, which a page refuses
		}
	}
	h := clampSafeAreaLength(m.Height)
	left := clampSafeAreaLength(m.Left)
	right := clampSafeAreaLength(m.Right)
	bottom := clampSafeAreaLength(m.Bottom)
	ctrlLeft := clampSafeAreaLength(m.ControlsLeft)
	ctrlRight := clampSafeAreaLength(m.ControlsRight)

	areaWidth := clampSafeAreaLength(vw - left - right)
	if vw == 0 {
		areaWidth = 0
	}
	regionHeight := bottom
	if h > regionHeight {
		regionHeight = h
	}
	var regions []Region
	if left > 0 {
		rw := left - ctrlLeft
		if rw < 0 {
			rw = left
		}
		regions = append(regions, Region{
			ID:     "window-controls",
			X:      ctrlLeft,
			Y:      0,
			Width:  clampSafeAreaLength(rw),
			Height: regionHeight,
		})
	}
	if right > 0 {
		rw := right - ctrlRight
		if rw < 0 {
			rw = right
		}
		rx := clampSafeAreaLength(vw - right)
		regions = append(regions, Region{
			ID:     "window-controls-right",
			X:      rx,
			Y:      0,
			Width:  clampSafeAreaLength(rw),
			Height: regionHeight,
		})
	}
	rightInset := right
	return Values{
		Insets: Insets{
			Top: h,
		},
		TitlebarArea: Rect{
			X:      left,
			Y:      0,
			Width:  areaWidth,
			Height: h,
		},
		TitlebarAreaInsetRight: &rightInset,
		Regions:                regions,
	}
}

// DefaultTitlebarValues returns baseline ERNDL-1209 titlebar-area and safe-area Values for a
// platform ("darwin", "windows", "linux", or fallback/browser default) before native metrics arrive.
func DefaultTitlebarValues(platform string, titlebarHeight, viewportWidth float64) Values {
	vw := clampSafeAreaLength(viewportWidth)
	switch strings.ToLower(strings.TrimSpace(platform)) {
	case "darwin", "macos":
		h := clampSafeAreaLength(titlebarHeight)
		if h <= 0 {
			h = DefaultDesktopTitlebarHeight
		}
		areaW := clampSafeAreaLength(vw - DefaultMacOSTitlebarLeft)
		if vw == 0 {
			areaW = 0
		}
		zero := 0.0
		return Values{
			Insets: Insets{
				Top: h,
			},
			TitlebarArea: Rect{
				X:      DefaultMacOSTitlebarLeft,
				Y:      0,
				Width:  areaW,
				Height: h,
			},
			TitlebarAreaInsetRight: &zero,
			Regions: []Region{
				{
					ID:     "window-controls",
					X:      DefaultMacOSControlsLeft,
					Y:      DefaultMacOSControlsLeft,
					Width:  DefaultMacOSControlsWidth,
					Height: DefaultMacOSControlsHeight,
				},
			},
		}
	case "windows":
		h := clampSafeAreaLength(titlebarHeight)
		if h <= 0 {
			h = DefaultDesktopTitlebarHeight
		}
		areaW := clampSafeAreaLength(vw - DefaultWindowsCaptionWidth)
		rx := areaW
		if vw == 0 {
			areaW = 0
			rx = 0
		}
		rightInset := DefaultWindowsCaptionWidth
		return Values{
			Insets: Insets{
				Top: h,
			},
			TitlebarArea: Rect{
				X:      0,
				Y:      0,
				Width:  areaW,
				Height: h,
			},
			TitlebarAreaInsetRight: &rightInset,
			Regions: []Region{
				{
					ID:     "window-controls-right",
					X:      rx,
					Y:      0,
					Width:  DefaultWindowsCaptionWidth,
					Height: h,
				},
			},
		}
	case "linux":
		h := clampSafeAreaLength(titlebarHeight)
		if h <= 0 {
			h = DefaultDesktopTitlebarHeight
		}
		zero := 0.0
		return Values{
			Insets: Insets{Top: h},
			TitlebarArea: Rect{
				X:      0,
				Y:      0,
				Width:  vw,
				Height: h,
			},
			TitlebarAreaInsetRight: &zero,
			Regions:                []Region{}, // never null, which a page refuses
		}
	default:
		// Browser / fallback defaults: no host-reserved controls, full viewport width.
		return Values{
			TitlebarArea: Rect{
				X:      0,
				Y:      0,
				Width:  vw,
				Height: clampSafeAreaLength(titlebarHeight),
			},
			Regions: []Region{}, // never null, which a page refuses
		}
	}
}
