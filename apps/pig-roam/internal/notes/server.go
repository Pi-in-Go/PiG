package notes

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// Pagination and author-resolution bounds matching apps/p4/plugins/notes/server.ts:24-30.
const (
	PageSize        = 50
	MaxAuthors      = 1_000
	hookCallTimeout = 10 * time.Second
)

// runUnlockedErr executes fn on a fresh unlocked goroutine so Chord host RPCs
// invoked from OS-thread-locked goroutines never mismatch coroutine thread locks.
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

// PersonName is a person's ID and current display name.
type PersonName struct {
	Person string
	Name   string
}

// PeopleResolver resolves live display names for a sorted batch of person IDs
// (capped at MaxAuthors by callers).
type PeopleResolver interface {
	PersonNames(ctx context.Context, personIDs []string) ([]PersonName, error)
}

// WorldPeopleResolver resolves person names from a *things.World.
type WorldPeopleResolver struct {
	World *things.World
}

// PersonNames looks up each person ID in World, returning entries for persons that still exist.
func (r WorldPeopleResolver) PersonNames(_ context.Context, personIDs []string) ([]PersonName, error) {
	if r.World == nil || len(personIDs) == 0 {
		return nil, nil
	}
	out := make([]PersonName, 0, len(personIDs))
	for _, id := range personIDs {
		// Use ServerCaller-equivalent lookup via Me(PersonCaller(id)) which reads the live person row.
		info, err := r.World.Me(things.PersonCaller(id))
		if err == nil && info != nil && info.Kind == "person" {
			out = append(out, PersonName{Person: info.Person, Name: info.Name})
		}
	}
	return out, nil
}

// Service implements the NotesKind server-side operations (making/deleted hooks,
// multi-author resolution, stateless page(), per-caller live list/more, and
// write methods) over NotesStore + PeopleResolver + optional *things.World.
// Upstream: apps/p4/plugins/notes/server.ts.
type Service struct {
	store  *StoreClient
	people PeopleResolver
	world  *things.World
}

// NewService constructs a Notes Service backed by store and people (and optional world for tick enforcement).
func NewService(store *StoreClient, people PeopleResolver, world *things.World) *Service {
	if people == nil && world != nil {
		people = WorldPeopleResolver{World: world}
	}
	return &Service{
		store:  store,
		people: people,
		world:  world,
	}
}

// RegisterWithWorld registers NotesKind and its making/deleted lifecycle hooks on world.
// Upstream: apps/p4/plugins/notes/server.ts:34-63.
func (s *Service) RegisterWithWorld(world *things.World) {
	if world == nil {
		return
	}
	s.world = world
	if s.people == nil {
		s.people = WorldPeopleResolver{World: world}
	}
	world.RegisterKind(NotesKind, &things.KindHookSet{
		Making: func(thingID, _ string, input any) error {
			text, ok, err := extractFirstNoteText(input)
			if err != nil {
				return err
			}
			if !ok {
				return nil
			}
			if s.store == nil {
				// No NotesStore bound yet (Chord inactive): refuse a first note rather than dropping it.
				return data.Invalid("args", "notes: the notes store is not available")
			}
			return runUnlockedErr(func() error {
				ctx, cancel := context.WithTimeout(context.Background(), hookCallTimeout)
				defer cancel()
				_, err := s.store.Add(ctx, thingID, text, things.ServerCaller())
				return err
			})
		},
		Deleted: func(thingID string) error {
			if s.store == nil {
				// Nothing was stored for the notebook without a bound NotesStore.
				return nil
			}
			return runUnlockedErr(func() error {
				ctx, cancel := context.WithTimeout(context.Background(), hookCallTimeout)
				defer cancel()
				return s.store.Clear(ctx, thingID)
			})
		},
	})
}

// MakingWithCaller runs the making hook with an explicit author Caller (matching upstream `callerOf(by)`).
func (s *Service) MakingWithCaller(ctx context.Context, thingID string, input any, author things.Caller) error {
	text, ok, err := extractFirstNoteText(input)
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	_, err = s.store.Add(ctx, thingID, text, author)
	return err
}

// Deleted clears a notebook's notes and order (idempotent).
func (s *Service) Deleted(ctx context.Context, thingID string) error {
	return s.store.Clear(ctx, thingID)
}

func extractFirstNoteText(input any) (string, bool, error) {
	if input == nil {
		return "", false, nil
	}
	m, ok := input.(map[string]any)
	if !ok {
		return "", false, nil
	}
	raw, exists := m["text"]
	if !exists || raw == nil {
		return "", false, nil
	}
	text, ok := raw.(string)
	if !ok {
		return "", false, data.Invalid("args", "notes: input.text must be a string")
	}
	if err := validateNoteText(text); err != nil {
		return "", false, err
	}
	return text, true, nil
}

// checkTick enforces that caller holds requiredTick on notebook in workspace when World is attached.
func (s *Service) checkTick(caller things.Caller, workspace, notebook, requiredTick string) error {
	if s.world == nil || caller.Kind == "server" {
		return nil
	}
	answers := s.world.Answers(workspace, caller)
	ans := answers[notebook]
	if ans == nil || !slices.Contains(ans.Ticks, requiredTick) {
		return data.Forbidden(fmt.Sprintf("notes: missing %s tick on %s", requiredTick, notebook))
	}
	return nil
}

// Order returns notebook's current display order ("newest" while unset).
func (s *Service) Order(ctx context.Context, caller things.Caller, workspace, notebook string) (NotesOrder, error) {
	if err := s.checkTick(caller, workspace, notebook, TickRead); err != nil {
		return "", err
	}
	return s.store.OrderOf(ctx, notebook)
}

// Page reads a stateless page of notes in the notebook's current order, with
// `<order>:<cursor>` prefix validation returning MsgOrderChanged when the order changed.
// Upstream: apps/p4/plugins/notes/server.ts:115-143.
func (s *Service) Page(ctx context.Context, caller things.Caller, workspace, notebook string, after *string) (NotesPage, error) {
	if err := s.checkTick(caller, workspace, notebook, TickRead); err != nil {
		return NotesPage{}, err
	}
	order, err := s.store.OrderOf(ctx, notebook)
	if err != nil {
		return NotesPage{}, err
	}
	prefix := string(order) + ":"
	rawAfter := ""
	if after != nil {
		if !strings.HasPrefix(*after, prefix) {
			return NotesPage{}, data.Invalid(
				"args",
				"notes: the notebook's order changed; read again from the start (without after)",
				messageToJSON(Message(MsgOrderChanged)),
			)
		}
		rawAfter = strings.TrimPrefix(*after, prefix)
	}
	items, nextCursor, err := s.store.NotesPage(ctx, notebook, order, PageSize, rawAfter)
	if err != nil {
		return NotesPage{}, err
	}
	named, err := s.resolveAuthors(ctx, items)
	if err != nil {
		return NotesPage{}, err
	}
	page := NotesPage{
		Order: order,
		Rows:  named,
	}
	if nextCursor != "" {
		page.Next = prefix + nextCursor
	}
	return page, nil
}

// Add adds a note to notebook authored by caller.
func (s *Service) Add(ctx context.Context, caller things.Caller, workspace, notebook, text string) (string, error) {
	if err := s.checkTick(caller, workspace, notebook, TickWrite); err != nil {
		return "", err
	}
	return s.store.Add(ctx, notebook, text, caller)
}

// Edit edits a note in notebook, updating its writtenAt and author to caller.
func (s *Service) Edit(ctx context.Context, caller things.Caller, workspace, notebook, noteID, text string) error {
	if err := s.checkTick(caller, workspace, notebook, TickWrite); err != nil {
		return err
	}
	return s.store.Edit(ctx, notebook, noteID, text, caller)
}

// Remove removes a note from notebook.
func (s *Service) Remove(ctx context.Context, caller things.Caller, workspace, notebook, noteID string) error {
	if err := s.checkTick(caller, workspace, notebook, TickWrite); err != nil {
		return err
	}
	return s.store.Remove(ctx, notebook, noteID)
}

// SetOrder sets notebook's display order.
func (s *Service) SetOrder(ctx context.Context, caller things.Caller, workspace, notebook string, order NotesOrder) error {
	if err := s.checkTick(caller, workspace, notebook, TickWrite); err != nil {
		return err
	}
	return s.store.SetOrder(ctx, notebook, order)
}

// OpenList creates a per-caller paginated notes list view (analogous to upstream `notesList`),
// loading PageSize rows initially and expanding by PageSize on More(). Changing the notebook's
// order resets the list back to its first page.
type CallerList struct {
	mu        sync.Mutex
	svc       *Service
	caller    things.Caller
	workspace string
	notebook  string
	order     NotesOrder
	pages     int
	// mapShared cache: preserves named Note values for unchanged StoredNotes when person names haven't changed.
	lastNames map[string]string
	noteCache map[string]cachedNote
}

type cachedNote struct {
	stored StoredNote
	named  Note
}

// OpenList opens a per-caller paginated list for notebook.
func (s *Service) OpenList(caller things.Caller, workspace, notebook string) *CallerList {
	return &CallerList{
		svc:       s,
		caller:    caller,
		workspace: workspace,
		notebook:  notebook,
		pages:     1,
		noteCache: make(map[string]cachedNote),
	}
}

// Value reads the currently loaded pages of the caller's list with live author names.
func (l *CallerList) Value(ctx context.Context) (NotesListValue, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.svc.checkTick(l.caller, l.workspace, l.notebook, TickRead); err != nil {
		return NotesListValue{}, err
	}
	order, err := l.svc.store.OrderOf(ctx, l.notebook)
	if err != nil {
		return NotesListValue{}, err
	}
	if l.order != "" && l.order != order {
		// Order changed: restart list at its first page.
		l.pages = 1
	}
	l.order = order

	limit := l.pages * PageSize
	items, next, err := l.svc.store.NotesPage(ctx, l.notebook, order, limit, "")
	if err != nil {
		return NotesListValue{}, err
	}
	persons := PersonsOf(items)
	if len(persons) > MaxAuthors {
		persons = persons[:MaxAuthors]
	}
	var resolved []PersonName
	if len(persons) > 0 && l.svc.people != nil {
		resolved, err = l.svc.people.PersonNames(ctx, persons)
		if err != nil {
			return NotesListValue{}, err
		}
	}
	namesMap := make(map[string]string, len(resolved))
	for _, p := range resolved {
		namesMap[p.Person] = p.Name
	}
	if !sameStringMap(l.lastNames, namesMap) {
		clear(l.noteCache)
		l.lastNames = namesMap
	}
	rows := make([]Note, len(items))
	for i, sn := range items {
		if cached, ok := l.noteCache[sn.Note]; ok && cached.stored == sn {
			rows[i] = cached.named
			continue
		}
		named := nameNote(sn, namesMap)
		l.noteCache[sn.Note] = cachedNote{stored: sn, named: named}
		rows[i] = named
	}
	return NotesListValue{
		Rows:      rows,
		MoreAfter: next != "",
	}, nil
}

// More loads the next page of notes into the caller's list.
func (l *CallerList) More(ctx context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.svc.checkTick(l.caller, l.workspace, l.notebook, TickRead); err != nil {
		return err
	}
	l.pages++
	return nil
}

// resolveAuthors resolves distinct person authors (capped at MaxAuthors) and maps StoredNotes to Notes.
func (s *Service) resolveAuthors(ctx context.Context, items []StoredNote) ([]Note, error) {
	persons := PersonsOf(items)
	if len(persons) > MaxAuthors {
		persons = persons[:MaxAuthors]
	}
	var resolved []PersonName
	if len(persons) > 0 && s.people != nil {
		var err error
		resolved, err = s.people.PersonNames(ctx, persons)
		if err != nil {
			return nil, err
		}
	}
	return NamedBy(resolved, items), nil
}

// PersonsOf returns the distinct person IDs among notes' authors, sorted.
// Upstream: apps/p4/plugins/notes/server.ts:146-148.
func PersonsOf(notes []StoredNote) []string {
	seen := make(map[string]struct{})
	for _, n := range notes {
		if n.Author.Kind == "person" && n.Author.Person != "" {
			seen[n.Author.Person] = struct{}{}
		}
	}
	if len(seen) == 0 {
		return nil
	}
	out := make([]string, 0, len(seen))
	for id := range seen {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

// NamedBy maps StoredNotes to Notes using resolved person names; any person
// missing from persons (past MaxAuthors or removed) falls back to their ID.
// Upstream: apps/p4/plugins/notes/server.ts:157-164.
func NamedBy(persons []PersonName, notes []StoredNote) []Note {
	names := make(map[string]string, len(persons))
	for _, p := range persons {
		names[p.Person] = p.Name
	}
	out := make([]Note, len(notes))
	for i, sn := range notes {
		out[i] = nameNote(sn, names)
	}
	return out
}

func nameNote(sn StoredNote, names map[string]string) Note {
	var author Author
	switch sn.Author.Kind {
	case "person":
		name, ok := names[sn.Author.Person]
		if !ok {
			name = sn.Author.Person
		}
		author = Author{Kind: "person", Person: sn.Author.Person, Name: name}
	case "agent":
		author = Author{Kind: "agent", Session: sn.Author.Session}
	default:
		author = Author{Kind: "server"}
	}
	return Note{
		Note:      sn.Note,
		Text:      sn.Text,
		WrittenAt: sn.WrittenAt,
		Author:    author,
	}
}

func sameStringMap(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if bv, ok := b[k]; !ok || bv != v {
			return false
		}
	}
	return true
}

// ServerFacet returns a Chord host.Facet serving NotesStore (`p4.notes.store`).
func ServerFacet(opts ...StoreOptions) host.Facet {
	return host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
		return ServeStore(fh, opts...)
	})
}
