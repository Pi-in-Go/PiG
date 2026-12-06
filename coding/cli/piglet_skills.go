package cli

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/MichaelKinsy/PiG/coding/extension"
	piglet "github.com/MichaelKinsy/PiG/coding/piglet"
	"github.com/MichaelKinsy/PiG/internal/codingagent"
)

// skillLoadResult holds the outcome of resolving and loading all skills for a
// session: from the piglet (if any), --skill flags, and convention dirs.
type skillLoadResult struct {
	// Defs are the fully-loaded skill definitions, ready for the system prompt
	// and /skill: command registration.
	Defs []*codingagent.SkillDef
	// Paths are the source paths from which Defs were loaded (for the
	// SkillPaths interactive-mode option and hot-reload).
	Paths       []string
	Diagnostics []extension.ResourceDiagnostic
}

// resolveAndLoadSkills resolves and loads every skill for the session.
//
// When a piglet declares skills, they are resolved and loaded *in addition
// to* (not instead of) the marketplace/convention skills that
// collectSkillInputs already gathered. This is the union semantics documented
// in the adwaraki piglet:
//
//	"Marketplace skills ... are inherited globally via settings.json packages:,
//	 so they load for any piglet ... without being redeclared here."
//
// If a piglet skill has the same name as a marketplace skill, the piglet
// version wins (it is the explicit declaration). Deduplication is by name,
// not by path: the two sources have different paths for the same skill.
//
// Extracted from main() so the piglet-skills → loadSkills wiring: the site
// of a bug where NoSkills was passed as loadSkills's kill-switch: is unit
// testable. The loadSkills call inside this function always passes false for
// noSkills: we always want to load explicitly-resolved inputs.
func resolveAndLoadSkills(p *piglet.Piglet, collectedSkillInputs []string) (*skillLoadResult, error) {
	if p == nil || len(p.Skills) == 0 {
		// No piglet skills: just load whatever collectSkillInputs gathered.
		defs, diagnostics, err := loadSkills(collectedSkillInputs, false)
		return &skillLoadResult{Defs: defs, Paths: collectedSkillInputs, Diagnostics: diagnostics}, err
	}

	marketDefs, diagnostics, err := loadSkills(collectedSkillInputs, false)
	if err != nil {
		return nil, err
	}
	defs, pigletSkillInputs, allDiagnostics, err := mergePigletSkills(p, marketDefs, diagnostics)
	if err != nil {
		return nil, err
	}

	// SkillPaths: union of marketplace + piglet paths, for callers that inspect resolved paths.
	allPaths := dedupStrings(append(append([]string{}, pigletSkillInputs...), collectedSkillInputs...))

	return &skillLoadResult{Defs: defs, Paths: allPaths, Diagnostics: allDiagnostics}, nil
}

// mergePigletSkills resolves p's file-origin and inline skills and overlays them onto
// marketDefs so Piglet declarations win on name conflicts and preserve declaration order.
func mergePigletSkills(p *piglet.Piglet, marketDefs []*codingagent.SkillDef, marketDiagnostics []extension.ResourceDiagnostic) ([]*codingagent.SkillDef, []string, []extension.ResourceDiagnostic, error) {
	resolved, errs := piglet.ResolveSkills(p)
	if len(errs) > 0 {
		return nil, nil, nil, fmt.Errorf("resolve Piglet skills: %w", errors.Join(errs...))
	}

	var pigletSkillInputs []string
	var inlineDefs []*codingagent.SkillDef
	for _, s := range p.Skills {
		if s.Content == "" {
			continue
		}
		inlineDefs = append(inlineDefs, &codingagent.SkillDef{
			Name:        s.Name,
			Description: s.Description,
			Body:        s.Content,
		})
	}
	for _, s := range resolved {
		pigletSkillInputs = append(pigletSkillInputs, s.Path)
	}

	// Load Piglet file-origin skills separately from ambient/collected skills so
	// ambient first-wins collision handling does not suppress an explicit Piglet selection.
	pigletDefs, pigletDiagnostics, err := loadSkills(pigletSkillInputs, false)
	if err != nil {
		return nil, nil, nil, err
	}

	byName := make(map[string]*codingagent.SkillDef, len(marketDefs)+len(pigletDefs)+len(inlineDefs))
	var orderedNames []string
	for _, d := range marketDefs {
		if _, exists := byName[d.Name]; !exists {
			byName[d.Name] = d
			orderedNames = append(orderedNames, d.Name)
		}
	}
	for _, d := range pigletDefs {
		if _, exists := byName[d.Name]; !exists {
			orderedNames = append(orderedNames, d.Name)
		}
		byName[d.Name] = d
	}
	for _, d := range inlineDefs {
		if _, exists := byName[d.Name]; !exists {
			orderedNames = append(orderedNames, d.Name)
		}
		byName[d.Name] = d
	}

	// pig additive (D202): the Piglet's own skills follow its declaration order, inline and file-origin alike, as one Piglet file's
	// merge with a base lists them; a Binary bakes its skills inline and an overlay adds file-origin ones after them.
	orderedNames = orderPigletSkills(p, resolved, marketDefs, pigletDefs, orderedNames)

	defs := make([]*codingagent.SkillDef, 0, len(orderedNames))
	for _, name := range orderedNames {
		defs = append(defs, byName[name])
	}

	return defs, pigletSkillInputs, append(marketDiagnostics, pigletDiagnostics...), nil
}

// pigletSkillLoader returns an interactive skill-reload callback when the active
// Piglet declares skills, so /reload and extension resources_discover keep Piglet
// file-origin and inline skills overlaid onto reloaded ambient/discovered paths.
func pigletSkillLoader(p *piglet.Piglet, cwd, agentDir string) func([]string) ([]*codingagent.SkillDef, []extension.ResourceDiagnostic, error) {
	if p == nil || len(p.Skills) == 0 {
		return nil
	}
	return func(paths []string) ([]*codingagent.SkillDef, []extension.ResourceDiagnostic, error) {
		nonEmpty := make([]string, 0, len(paths))
		for _, path := range paths {
			if path != "" {
				nonEmpty = append(nonEmpty, path)
			}
		}
		loaded, err := codingagent.LoadSkills(codingagent.LoadSkillsOptions{
			CWD:        cwd,
			AgentDir:   agentDir,
			SkillPaths: nonEmpty,
		})
		if err != nil {
			return nil, nil, err
		}
		defs, _, diagnostics, err := mergePigletSkills(p, loaded.Skills, loaded.Diagnostics)
		if err != nil {
			return nil, nil, err
		}
		return rpcResolvedSkills(defs, p), diagnostics, nil
	}
}

// orderPigletSkills keeps the ambient skills where they are and puts the skills the Piglet adds in the Piglet's declaration order.
func orderPigletSkills(p *piglet.Piglet, resolved []piglet.ResolvedSkill, marketDefs, pigletDefs []*codingagent.SkillDef, names []string) []string {
	ambient := make(map[string]bool, len(marketDefs))
	for _, d := range marketDefs {
		ambient[d.Name] = true
	}
	var declared []string
	for _, entry := range p.Skills {
		if entry.Content != "" {
			declared = append(declared, entry.Name)
			continue
		}
		for _, r := range resolved {
			if r.Entry.Name != entry.Name {
				continue
			}
			for _, d := range pigletDefs {
				if strings.HasPrefix(d.FilePath, r.Path) {
					declared = append(declared, d.Name)
				}
			}
		}
	}
	var out, added []string
	for _, name := range names {
		if ambient[name] {
			out = append(out, name)
		} else {
			added = append(added, name)
		}
	}
	slices.SortStableFunc(added, func(a, b string) int {
		return indexOrEnd(declared, a, len(added)) - indexOrEnd(declared, b, len(added))
	})
	return append(out, added...)
}

func indexOrEnd(list []string, name string, end int) int {
	if i := slices.Index(list, name); i >= 0 {
		return i
	}
	return len(list) + end
}
