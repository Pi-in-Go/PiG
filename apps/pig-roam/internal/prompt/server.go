package prompt

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// Ported from apps/p4/plugins/prompt/server.ts.

const hookCallTimeout = 10 * time.Second

// runUnlockedErr executes fn on a fresh goroutine so Chord host RPCs invoked from
// OS-thread-locked goroutines never collide with coroutine thread locks.
func runUnlockedErr(fn func() error) error {
	var err error
	done := make(chan struct{})
	go func() {
		defer close(done)
		err = fn()
	}()
	<-done
	return err
}

// ServerFacet returns a Chord host.Facet serving PromptStore, AgentsFilesStore,
// SkillsStore, and TemplatesStore (server.ts:22-68).
func ServerFacet() host.Facet {
	return host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
		if err := ServeStore(fh); err != nil {
			return err
		}
		if err := ServeAgentsFilesStore(fh); err != nil {
			return err
		}
		return ServeSwitchesKinds(fh)
	})
}

// Service implements the prompt plugin's server-side thing operations (making/deleted lifecycle hooks,
// tick enforcement, and typed read/set methods for InstructionsKind, AgentsFilesKind, SkillsKind,
// and TemplatesKind) over the Chord stores and optional *things.World (server.ts:22-68).
type Service struct {
	instructions *PromptStoreClient
	agentsFiles  *AgentsFilesStoreClient
	skills       *SwitchesStoreClient
	templates    *SwitchesStoreClient
	world        *things.World
}

// ServiceStores groups the four Chord store clients used by Service.
type ServiceStores struct {
	Instructions *PromptStoreClient
	AgentsFiles  *AgentsFilesStoreClient
	Skills       *SwitchesStoreClient
	Templates    *SwitchesStoreClient
}

// NewService constructs a prompt Service backed by stores and optional world for tick enforcement.
func NewService(stores ServiceStores, world *things.World) *Service {
	return &Service{
		instructions: stores.Instructions,
		agentsFiles:  stores.AgentsFiles,
		skills:       stores.Skills,
		templates:    stores.Templates,
		world:        world,
	}
}

// RegisterWithWorld registers all four prompt kinds and their making/deleted hooks on world
// (server.ts:24-66).
func (s *Service) RegisterWithWorld(world *things.World) {
	if world == nil {
		return
	}
	s.world = world

	world.RegisterKind(InstructionsKind, &things.KindHookSet{
		Making: func(thingID, _ string, input any) error {
			text, ok, err := extractOptionalString(input, "text")
			if err != nil || !ok {
				return err
			}
			if s.instructions == nil {
				return data.Invalid("args", "prompt: instructions store is not available")
			}
			return runUnlockedErr(func() error {
				ctx, cancel := context.WithTimeout(context.Background(), hookCallTimeout)
				defer cancel()
				return s.instructions.Set(ctx, InstructionsID(thingID), text)
			})
		},
		Deleted: func(thingID string) error {
			if s.instructions == nil {
				return nil
			}
			return runUnlockedErr(func() error {
				ctx, cancel := context.WithTimeout(context.Background(), hookCallTimeout)
				defer cancel()
				return s.instructions.Clear(ctx, InstructionsID(thingID))
			})
		},
	})

	world.RegisterKind(AgentsFilesKind, &things.KindHookSet{
		Making: func(thingID, _ string, input any) error {
			sw, err := extractSomeAgentsFilesSwitches(input)
			if err != nil || sw.Empty() {
				return err
			}
			if s.agentsFiles == nil {
				return data.Invalid("args", "prompt: agents-files store is not available")
			}
			return runUnlockedErr(func() error {
				ctx, cancel := context.WithTimeout(context.Background(), hookCallTimeout)
				defer cancel()
				return s.agentsFiles.Set(ctx, AgentsFilesID(thingID), sw)
			})
		},
		Deleted: func(thingID string) error {
			if s.agentsFiles == nil {
				return nil
			}
			return runUnlockedErr(func() error {
				ctx, cancel := context.WithTimeout(context.Background(), hookCallTimeout)
				defer cancel()
				return s.agentsFiles.Clear(ctx, AgentsFilesID(thingID))
			})
		},
	})

	registerSwitchesKind := func(kind *things.ThingKind, store *SwitchesStoreClient) {
		world.RegisterKind(kind, &things.KindHookSet{
			Making: func(thingID, _ string, input any) error {
				sw, err := extractSomeSwitches(input)
				if err != nil || sw.Empty() {
					return err
				}
				if store == nil {
					return data.Invalid("args", fmt.Sprintf("prompt: %s store is not available", kind.Name))
				}
				return runUnlockedErr(func() error {
					ctx, cancel := context.WithTimeout(context.Background(), hookCallTimeout)
					defer cancel()
					return store.Set(ctx, thingID, sw)
				})
			},
			Deleted: func(thingID string) error {
				if store == nil {
					return nil
				}
				return runUnlockedErr(func() error {
					ctx, cancel := context.WithTimeout(context.Background(), hookCallTimeout)
					defer cancel()
					return store.Clear(ctx, thingID)
				})
			},
		})
	}
	registerSwitchesKind(SkillsKind, s.skills)
	registerSwitchesKind(TemplatesKind, s.templates)
}

func (s *Service) checkTick(caller things.Caller, workspace, thingID, requiredTick string) error {
	if s.world == nil || caller.Kind == "server" {
		return nil
	}
	answers := s.world.Answers(workspace, caller)
	ans := answers[thingID]
	if ans == nil || !slices.Contains(ans.Ticks, requiredTick) {
		return data.Forbidden(fmt.Sprintf("prompt: missing %s tick on %s", requiredTick, thingID))
	}
	return nil
}

// InstructionsText reads an instructions thing's text (requires TickRead).
func (s *Service) InstructionsText(ctx context.Context, caller things.Caller, workspace string, thing InstructionsID) (string, error) {
	if err := s.checkTick(caller, workspace, string(thing), TickRead); err != nil {
		return "", err
	}
	return s.instructions.Text(ctx, thing)
}

// SetInstructionsText replaces an instructions thing's text (requires TickEdit).
func (s *Service) SetInstructionsText(ctx context.Context, caller things.Caller, workspace string, thing InstructionsID, text string) error {
	if err := s.checkTick(caller, workspace, string(thing), TickEdit); err != nil {
		return err
	}
	return s.instructions.Set(ctx, thing, text)
}

// AgentsFilesSwitches reads an AGENTS.md files thing's switches (requires TickRead).
func (s *Service) AgentsFilesSwitches(ctx context.Context, caller things.Caller, workspace string, thing AgentsFilesID) (AgentsFilesSwitches, error) {
	if err := s.checkTick(caller, workspace, string(thing), TickRead); err != nil {
		return AgentsFilesSwitches{}, err
	}
	return s.agentsFiles.Switches(ctx, thing)
}

// SetAgentsFilesSwitches updates an AGENTS.md files thing's switches (requires TickEdit).
func (s *Service) SetAgentsFilesSwitches(ctx context.Context, caller things.Caller, workspace string, thing AgentsFilesID, sw SomeAgentsFilesSwitches) error {
	if err := s.checkTick(caller, workspace, string(thing), TickEdit); err != nil {
		return err
	}
	return s.agentsFiles.Set(ctx, thing, sw)
}

// SkillsSwitches reads a skills thing's switches (requires TickRead).
func (s *Service) SkillsSwitches(ctx context.Context, caller things.Caller, workspace string, thing SkillsID) (Switches, error) {
	if err := s.checkTick(caller, workspace, string(thing), TickRead); err != nil {
		return Switches{}, err
	}
	return s.skills.Switches(ctx, string(thing))
}

// SetSkillsSwitches updates a skills thing's switches (requires TickEdit).
func (s *Service) SetSkillsSwitches(ctx context.Context, caller things.Caller, workspace string, thing SkillsID, sw SomeSwitches) error {
	if err := s.checkTick(caller, workspace, string(thing), TickEdit); err != nil {
		return err
	}
	return s.skills.Set(ctx, string(thing), sw)
}

// TemplatesSwitches reads a templates thing's switches (requires TickRead).
func (s *Service) TemplatesSwitches(ctx context.Context, caller things.Caller, workspace string, thing TemplatesID) (Switches, error) {
	if err := s.checkTick(caller, workspace, string(thing), TickRead); err != nil {
		return Switches{}, err
	}
	return s.templates.Switches(ctx, string(thing))
}

// SetTemplatesSwitches updates a templates thing's switches (requires TickEdit).
func (s *Service) SetTemplatesSwitches(ctx context.Context, caller things.Caller, workspace string, thing TemplatesID, sw SomeSwitches) error {
	if err := s.checkTick(caller, workspace, string(thing), TickEdit); err != nil {
		return err
	}
	return s.templates.Set(ctx, string(thing), sw)
}

func extractOptionalString(input any, key string) (string, bool, error) {
	if input == nil {
		return "", false, nil
	}
	m, ok := input.(map[string]any)
	if !ok {
		return "", false, nil
	}
	raw, exists := m[key]
	if !exists || raw == nil {
		return "", false, nil
	}
	s, ok := raw.(string)
	if !ok {
		return "", false, data.Invalid("args", fmt.Sprintf("prompt: input.%s must be a string", key))
	}
	return s, true, nil
}

func extractOptionalBool(m map[string]any, key string) (*bool, error) {
	raw, exists := m[key]
	if !exists || raw == nil {
		return nil, nil
	}
	b, ok := raw.(bool)
	if !ok {
		return nil, data.Invalid("args", fmt.Sprintf("prompt: input.%s must be a boolean", key))
	}
	return &b, nil
}

func extractSomeAgentsFilesSwitches(input any) (SomeAgentsFilesSwitches, error) {
	if input == nil {
		return SomeAgentsFilesSwitches{}, nil
	}
	if sw, ok := input.(SomeAgentsFilesSwitches); ok {
		return sw, nil
	}
	m, ok := input.(map[string]any)
	if !ok {
		return SomeAgentsFilesSwitches{}, nil
	}
	sg, err := extractOptionalBool(m, "serverGlobal")
	if err != nil {
		return SomeAgentsFilesSwitches{}, err
	}
	mg, err := extractOptionalBool(m, "machineGlobal")
	if err != nil {
		return SomeAgentsFilesSwitches{}, err
	}
	wf, err := extractOptionalBool(m, "workingFolder")
	if err != nil {
		return SomeAgentsFilesSwitches{}, err
	}
	return SomeAgentsFilesSwitches{
		ServerGlobal:  sg,
		MachineGlobal: mg,
		WorkingFolder: wf,
	}, nil
}

func extractSomeSwitches(input any) (SomeSwitches, error) {
	if input == nil {
		return SomeSwitches{}, nil
	}
	if sw, ok := input.(SomeSwitches); ok {
		return sw, nil
	}
	m, ok := input.(map[string]any)
	if !ok {
		return SomeSwitches{}, nil
	}
	u, err := extractOptionalBool(m, "user")
	if err != nil {
		return SomeSwitches{}, err
	}
	p, err := extractOptionalBool(m, "project")
	if err != nil {
		return SomeSwitches{}, err
	}
	return SomeSwitches{User: u, Project: p}, nil
}
