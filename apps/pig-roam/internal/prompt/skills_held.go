package prompt

import (
	"context"
	"sync"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
)

// Ported from apps/p4/plugins/prompt/skills-held.ts.

// SkillsLocationProvider resolves a conversation's current working Location.
type SkillsLocationProvider interface {
	Location(ctx context.Context, conversation harness.ConversationKey) (*harness.Location, error)
}

// HeldSkillsList represents one held SkillsList reference for a location.
type HeldSkillsList interface {
	// WaitFirstLook waits until the list finishes its first look or fails/ends.
	WaitFirstLook(ctx context.Context) (Looked[FoundSkillsResult], bool, error)
	// Release lets go of the held list.
	Release()
}

// SkillsListHoldFunc opens a held SkillsList for (workspace, location) scoped to holdCtx.
type SkillsListHoldFunc func(holdCtx context.Context, workspace base.WorkspaceId, loc harness.Location) HeldSkillsList

type skillsHolder struct {
	workspace base.WorkspaceId
	ctx       context.Context
	holdFn    SkillsListHoldFunc
}

// SkillsHeld tracks one held SkillsList per active conversation location on a session worker
// (skills-held.ts:24-122).
type SkillsHeld struct {
	mu          sync.Mutex
	provider    SkillsLocationProvider
	wanted      map[string]harness.Location
	holder      *skillsHolder
	held        map[string]HeldSkillsList
	syncedOnce  sync.Once
	synced      chan struct{}
	holdingOnce sync.Once
	holding     chan struct{}
}

// NewSkillsHeld constructs an empty SkillsHeld tracker.
func NewSkillsHeld() *SkillsHeld {
	return &SkillsHeld{
		wanted:  make(map[string]harness.Location),
		held:    make(map[string]HeldSkillsList),
		synced:  make(chan struct{}),
		holding: make(chan struct{}),
	}
}

// Attach connects or replaces the harness location provider (skills-held.ts:35-37).
func (s *SkillsHeld) Attach(provider SkillsLocationProvider) {
	s.mu.Lock()
	s.provider = provider
	s.mu.Unlock()
}

// Sync holds a list for each location in locations and releases lists no longer wanted
// (skills-held.ts:40-44).
func (s *SkillsHeld) Sync(locations map[harness.ConversationKey]harness.Location) {
	wanted := make(map[string]harness.Location, len(locations))
	for _, loc := range locations {
		wanted[LocationKey(loc)] = loc
	}
	s.mu.Lock()
	s.wanted = wanted
	toRelease := s.reconcileLocked()
	s.mu.Unlock()

	for _, h := range toRelease {
		h.Release()
	}
	s.syncedOnce.Do(func() { close(s.synced) })
}

// Hold binds the workspace and effect context under which SkillsList references are held
// (skills-held.ts:50-66).
func (s *SkillsHeld) Hold(ctx context.Context, workspace base.WorkspaceId, holdFn SkillsListHoldFunc) {
	holder := &skillsHolder{workspace: workspace, ctx: ctx, holdFn: holdFn}
	s.mu.Lock()
	s.holder = holder
	clear(s.held)
	toRelease := s.reconcileLocked()
	s.mu.Unlock()

	for _, h := range toRelease {
		h.Release()
	}
	if ctx.Done() != nil {
		go func() {
			<-ctx.Done()
			s.mu.Lock()
			if s.holder == holder {
				s.holder = nil
				clear(s.held)
			}
			s.mu.Unlock()
		}()
	}
	s.holdingOnce.Do(func() { close(s.holding) })
}

// Ready resolves once Sync and Hold have occurred and every held list has completed its first look
// (skills-held.ts:72-75).
func (s *SkillsHeld) Ready(ctx context.Context) error {
	select {
	case <-s.synced:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case <-s.holding:
	case <-ctx.Done():
		return ctx.Err()
	}

	s.mu.Lock()
	lists := make([]HeldSkillsList, 0, len(s.held))
	for _, h := range s.held {
		lists = append(lists, h)
	}
	s.mu.Unlock()

	for _, h := range lists {
		if _, _, err := h.WaitFirstLook(ctx); err != nil {
			return err
		}
	}
	return nil
}

// Location resolves conversation's current working location via the attached provider (skills-held.ts:78-80).
func (s *SkillsHeld) Location(ctx context.Context, conversation harness.ConversationKey) (*harness.Location, error) {
	s.mu.Lock()
	p := s.provider
	s.mu.Unlock()
	if p == nil {
		return nil, nil
	}
	return p.Location(ctx, conversation)
}

// At returns the skills found at location once its list completes its first look, or nil if unavailable
// (skills-held.ts:86-93).
func (s *SkillsHeld) At(ctx context.Context, loc harness.Location) (*FoundSkillsResult, error) {
	held := s.heldAt(loc)
	if held == nil {
		return nil, nil
	}
	looked, live, err := held.WaitFirstLook(ctx)
	if err != nil {
		return nil, err
	}
	if !live || looked.Kind != LookedFound || looked.Value == nil {
		return nil, nil
	}
	return looked.Value, nil
}

func (s *SkillsHeld) heldAt(loc harness.Location) HeldSkillsList {
	key := LocationKey(loc)
	s.mu.Lock()
	defer s.mu.Unlock()
	if existing, ok := s.held[key]; ok {
		return existing
	}
	if s.holder == nil || s.holder.holdFn == nil {
		return nil
	}
	made := s.holder.holdFn(s.holder.ctx, s.holder.workspace, loc)
	if made != nil {
		s.held[key] = made
	}
	return made
}

func (s *SkillsHeld) reconcileLocked() []HeldSkillsList {
	var toRelease []HeldSkillsList
	for key, h := range s.held {
		if _, ok := s.wanted[key]; !ok {
			delete(s.held, key)
			toRelease = append(toRelease, h)
		}
	}
	if s.holder == nil || s.holder.holdFn == nil {
		return toRelease
	}
	for key, loc := range s.wanted {
		if _, exists := s.held[key]; !exists {
			if made := s.holder.holdFn(s.holder.ctx, s.holder.workspace, loc); made != nil {
				s.held[key] = made
			}
		}
	}
	return toRelease
}

// LiveSkillsListHandle adapts a *LiveLocation[FoundSkillsResult] to HeldSkillsList.
type LiveSkillsListHandle struct {
	LiveLoc *LiveLocation[FoundSkillsResult]
	Refused bool
}

// WaitFirstLook implements HeldSkillsList.
func (h *LiveSkillsListHandle) WaitFirstLook(ctx context.Context) (Looked[FoundSkillsResult], bool, error) {
	if h == nil || h.Refused || h.LiveLoc == nil {
		return FailedLooked[FoundSkillsResult](), false, nil
	}
	looked, err := h.LiveLoc.WaitFirstLook(ctx)
	if err != nil {
		return looked, false, err
	}
	return looked, true, nil
}

// Release implements HeldSkillsList.
func (h *LiveSkillsListHandle) Release() {
	if h != nil && h.LiveLoc != nil {
		h.LiveLoc.Close()
	}
}
