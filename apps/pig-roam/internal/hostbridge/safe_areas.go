package hostbridge

import "strconv"

// SafeAreaProperty binds one `:root` CSS custom property name to its numeric extractor in Values.
// Upstream: apps/p4/plugins/host-bridge/safe-areas.ts (`PROPERTIES`).
type SafeAreaProperty struct {
	Name  string
	Value func(Values) float64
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
	{Name: "--titlebar-area-width", Value: func(v Values) float64 { return v.TitlebarArea.Width }},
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

// ApplySafeAreas writes all eight safe-area and titlebar-area custom properties for values to target.
// Upstream: apps/p4/plugins/host-bridge/safe-areas.ts (`applySafeAreas`).
func ApplySafeAreas(target StyleTarget, values Values) {
	for _, prop := range SafeAreaProperties {
		target.SetProperty(prop.Name, FormatPixels(prop.Value(values)))
	}
}

// RemoveSafeAreas removes all eight safe-area and titlebar-area custom properties from target.
// Upstream: apps/p4/plugins/host-bridge/safe-areas.ts (`removeSafeAreas`).
func RemoveSafeAreas(target StyleTarget) {
	for _, prop := range SafeAreaProperties {
		target.RemoveProperty(prop.Name)
	}
}

// FormatSafeAreaCSS returns a map of all eight safe-area custom property names to their `<n>px` strings.
func FormatSafeAreaCSS(values Values) map[string]string {
	out := make(map[string]string, len(SafeAreaProperties))
	for _, prop := range SafeAreaProperties {
		out[prop.Name] = FormatPixels(prop.Value(values))
	}
	return out
}
