package cli

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/MichaelKinsy/PiG/coding/extension/host/subprocess"
	"github.com/MichaelKinsy/PiG/coding/packagecontent"
	piglet "github.com/MichaelKinsy/PiG/coding/piglet"
	"github.com/MichaelKinsy/PiG/internal/codingagent"
)

// pigletAmbientExtensionOptIns returns the set of ambient extension names opted
// back in for p via global settings.json (pigletAmbientExtensions).
// pig additive (D666).
func pigletAmbientExtensionOptIns(p *piglet.Piglet, sm *codingagent.SettingsManager) map[string]bool {
	if p == nil || sm == nil {
		return nil
	}
	names := sm.GetPigletAmbientExtensions(p.Name)
	if len(names) == 0 {
		return nil
	}
	allowed := make(map[string]bool, len(names))
	for _, name := range names {
		allowed[name] = true
	}
	return allowed
}

// ambientExtensionName returns the stable public name of an ambient extension
// config (directory name for index/main/extension entry files, stem otherwise).
func ambientExtensionName(cfg subprocess.ExtConfig) string {
	path := cfg.Source
	if path == "" {
		path = cfg.Path
	}
	if path != "" {
		if name, err := packagecontent.PublicName(packagecontent.Extensions, path, ""); err == nil && name != "" {
			return name
		}
	}
	if cfg.Name != "" {
		return cfg.Name
	}
	if path != "" {
		return filepath.Base(path)
	}
	return ""
}

// isAmbientExtConfig reports whether cfg came from ambient discovery (user or
// project scope, including configured settings packages) rather than CLI -e,
// built-in, or Piglet declarations.
func isAmbientExtConfig(cfg subprocess.ExtConfig) bool {
	return cfg.SourceInfo.Scope == "user" || cfg.SourceInfo.Scope == "project"
}

// isolatedAmbientExtension describes an ambient extension skipped because the
// active Piglet declared ambientIsolation.extensions: true.
type isolatedAmbientExtension struct {
	Name  string
	Path  string
	Scope string
}

// applyPigletAmbientExtensionIsolation filters ambient extensions from configs
// when p declares ambientIsolation.extensions: true, keeping any ambient
// extension whose name is in optIns (and keeping all CLI -e / non-ambient
// configs). Returns the kept configs and the skipped ambient extensions.
// pig additive (D666).
func applyPigletAmbientExtensionIsolation(p *piglet.Piglet, configs []subprocess.ExtConfig, optIns map[string]bool) ([]subprocess.ExtConfig, []isolatedAmbientExtension) {
	if !p.IsolatesAmbientExtensions() {
		return configs, nil
	}
	kept := make([]subprocess.ExtConfig, 0, len(configs))
	var skipped []isolatedAmbientExtension
	for _, cfg := range configs {
		if !isAmbientExtConfig(cfg) {
			kept = append(kept, cfg)
			continue
		}
		name := ambientExtensionName(cfg)
		if optIns[name] {
			kept = append(kept, cfg)
			continue
		}
		path := cfg.Source
		if path == "" {
			path = cfg.Path
		}
		skipped = append(skipped, isolatedAmbientExtension{
			Name:  name,
			Path:  path,
			Scope: cfg.SourceInfo.Scope,
		})
	}
	return kept, skipped
}

// pigletAmbientIsolationDiagnostics formats non-fatal startup diagnostics for
// ambient extensions skipped by ambientIsolation.extensions: true, naming each
// skipped extension and the settings.json key that opts it back in.
func pigletAmbientIsolationDiagnostics(pigletName string, skipped []isolatedAmbientExtension) []codingagent.AgentSessionRuntimeDiagnostic {
	if len(skipped) == 0 {
		return nil
	}
	diagnostics := make([]codingagent.AgentSessionRuntimeDiagnostic, 0, len(skipped))
	for _, item := range skipped {
		diagnostics = append(diagnostics, codingagent.AgentSessionRuntimeDiagnostic{
			Type: "warning",
			Message: fmt.Sprintf(
				`Extension %q (%s) not loaded: piglet %q isolates ambient extensions (to opt in, add %q to settings.json pigletAmbientExtensions[%q] or pigletAmbientExtensions["*"])`,
				item.Name, item.Path, pigletName, item.Name, pigletName,
			),
		})
	}
	return diagnostics
}

// pigletAmbientIsolationHint returns the settings.json hint for opting an
// ambient extension back into an isolated piglet.
func pigletAmbientIsolationHint(pigletName, extName string) string {
	return fmt.Sprintf(`add %q to settings.json pigletAmbientExtensions[%q] or pigletAmbientExtensions["*"]`, extName, pigletName)
}

// pigletAmbientPromptFlags returns a copy of flags with NoPromptTemplates and
// NoThemes set when p isolates ambient prompts or themes.
func applyPigletAmbientResourceFlags(p *piglet.Piglet, flags Args) Args {
	if p.IsolatesAmbientPrompts() {
		flags.NoPromptTemplates = true
	}
	if p.IsolatesAmbientThemes() {
		flags.NoThemes = true
	}
	return flags
}

// pigletAmbientExtensionOptedIn reports whether extName is opted in for p
// under sm's global settings.
func pigletAmbientExtensionOptedIn(p *piglet.Piglet, sm *codingagent.SettingsManager, extName string) bool {
	if p == nil || sm == nil || extName == "" {
		return false
	}
	return slices.Contains(sm.GetPigletAmbientExtensions(p.Name), strings.TrimSpace(extName))
}
