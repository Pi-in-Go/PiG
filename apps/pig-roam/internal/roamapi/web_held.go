package roamapi

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// Page held-object sharing, lingering, and follow-union management
// (apps/p4/src/api/v1/web/held.ts).

const (
	// HeldLingerMs is how long an unused reference lingers before release (30s).
	HeldLingerMs = 30_000
	// HeldLingerCap is the maximum number of lingering unused references at once.
	HeldLingerCap = 32
)

// FollowSpec describes what followed members a holder requests.
type FollowSpec struct {
	All     bool
	Members []string
}

// HeldOptions configures HeldStore linger duration and cap.
type HeldOptions struct {
	Linger time.Duration
	Cap    int
}

// HoldingHost is the subset of host.Host needed by HeldStore.
type HoldingHost interface {
	Hold(ctx context.Context, typ *contracts.Contract, params any, options host.GetOptions) (*host.Reference, error)
}

// HeldOutcomeKind identifies a useHeldOutcome result kind.
type HeldOutcomeKind string

const (
	HeldOutcomeNone    HeldOutcomeKind = "none"
	HeldOutcomeHeld    HeldOutcomeKind = "held"
	HeldOutcomeRefused HeldOutcomeKind = "refused"
)

// HeldOutcome represents none, held, or refused.
type HeldOutcome struct {
	Kind  HeldOutcomeKind
	Ref   *host.Reference
	Error error
}

// Taken is the result of HeldStore.Take.
type Taken struct {
	Kind  HeldOutcomeKind // "held" or "refused"
	Ref   *host.Reference
	Error error
	Fresh bool
	Give  func()
}

type heldEntry struct {
	typ      *contracts.Contract
	key      string
	ref      *host.Reference
	users    int
	timer    *time.Timer
	lingerID uint64
	followed map[string]bool
	all      bool
	lease    func()
	cancel   context.CancelFunc
}

type heldRefusal struct {
	typ     *contracts.Contract
	key     string
	err     error
	readers int
}

// HeldStore shares held references per (contract, paramsKey) across readers,
// lingers unused references up to Cap, and maintains the union of followed members.
type HeldStore struct {
	mu        sync.Mutex
	host      HoldingHost
	opts      HeldOptions
	entries   map[*contracts.Contract]map[string]*heldEntry
	lingering []*heldEntry // FIFO order of when lingering started
	lingerSeq uint64
	refusals  map[*contracts.Contract]map[string]*heldRefusal
}

// NewHeldStore creates a HeldStore for h.
func NewHeldStore(h HoldingHost, opts HeldOptions) *HeldStore {
	if opts.Linger <= 0 {
		opts.Linger = HeldLingerMs * time.Millisecond
	}
	if opts.Cap < 0 {
		opts.Cap = HeldLingerCap
	}
	return &HeldStore{
		host:     h,
		opts:     opts,
		entries:  make(map[*contracts.Contract]map[string]*heldEntry),
		refusals: make(map[*contracts.Contract]map[string]*heldRefusal),
	}
}

var (
	heldStoresMu sync.Mutex
	heldStores   = make(map[HoldingHost]*HeldStore)
)

// HeldStoreOf returns the singleton HeldStore for h.
func HeldStoreOf(h HoldingHost) *HeldStore {
	heldStoresMu.Lock()
	defer heldStoresMu.Unlock()
	s, ok := heldStores[h]
	if !ok {
		s = NewHeldStore(h, HeldOptions{
			Linger: HeldLingerMs * time.Millisecond,
			Cap:    HeldLingerCap,
		})
		heldStores[h] = s
	}
	return s
}

// Peek returns the currently held reference for (typ, key) without taking a lease.
func (s *HeldStore) Peek(typ *contracts.Contract, key string) *host.Reference {
	s.mu.Lock()
	defer s.mu.Unlock()
	byKey := s.entries[typ]
	if byKey == nil {
		return nil
	}
	e := byKey[key]
	if e == nil {
		return nil
	}
	return e.ref
}

// Lingering returns how many references are currently lingering with zero users.
func (s *HeldStore) Lingering() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.lingering)
}

// Take acquires a shared lease on typ(params) keyed by key, following follow if provided.
func (s *HeldStore) Take(typ *contracts.Contract, params any, key string, follow *FollowSpec) Taken {
	s.mu.Lock()
	if byKey := s.refusals[typ]; byKey != nil {
		if standing := byKey[key]; standing != nil {
			t := s.refusedLocked(standing, false)
			s.mu.Unlock()
			return t
		}
	}

	var entry *heldEntry
	if byKey := s.entries[typ]; byKey != nil {
		entry = byKey[key]
	}
	if entry != nil && entry.ref.State().Value().Kind == host.RefStateEnded {
		s.forgetLocked(entry)
		entry = nil
	}

	if entry == nil {
		var getOpts host.GetOptions
		if follow != nil {
			if follow.All {
				getOpts.FollowAll = true
			} else {
				getOpts.Follow = slices.Clone(follow.Members)
			}
		}
		// Release lock around Hold/FollowMembers if needed; Hold is synchronous.
		ref, err := s.host.Hold(context.Background(), typ, params, getOpts)
		if err != nil {
			if namesNoFollowedMember(err) {
				s.mu.Unlock()
				return refusedAlone(err)
			}
			r := &heldRefusal{typ: typ, key: key, err: err}
			byKey := s.refusals[typ]
			if byKey == nil {
				byKey = make(map[string]*heldRefusal)
				s.refusals[typ] = byKey
			}
			byKey[key] = r
			t := s.refusedLocked(r, true)
			s.mu.Unlock()
			return t
		}

		watchCtx, cancel := context.WithCancel(context.Background())
		entry = &heldEntry{
			typ:    typ,
			key:    key,
			ref:    ref,
			cancel: cancel,
		}
		if follow != nil {
			if follow.All {
				entry.all = true
			} else {
				entry.followed = make(map[string]bool, len(follow.Members))
				for _, m := range follow.Members {
					entry.followed[m] = true
				}
			}
		}
		byKey := s.entries[typ]
		if byKey == nil {
			byKey = make(map[string]*heldEntry)
			s.entries[typ] = byKey
		}
		byKey[key] = entry
		s.followStateLocked(entry, watchCtx)
	} else if follow != nil {
		if err := s.followAlsoLocked(entry, follow); err != nil {
			s.mu.Unlock()
			return refusedAlone(err)
		}
	}

	s.useLocked(entry)
	used := entry
	s.mu.Unlock()

	var once sync.Once
	return Taken{
		Kind: HeldOutcomeHeld,
		Ref:  used.ref,
		Give: func() {
			once.Do(func() {
				s.unuse(used)
			})
		},
	}
}

// Drain immediately releases every lingering reference and clears its timer.
func (s *HeldStore) Drain() {
	s.mu.Lock()
	snapshot := slices.Clone(s.lingering)
	for _, entry := range snapshot {
		s.forgetLocked(entry)
	}
	s.mu.Unlock()
	for _, entry := range snapshot {
		entry.ref.Release()
	}
}

func (s *HeldStore) refusedLocked(r *heldRefusal, fresh bool) Taken {
	r.readers++
	var once sync.Once
	return Taken{
		Kind:  HeldOutcomeRefused,
		Error: r.err,
		Fresh: fresh,
		Give: func() {
			once.Do(func() {
				s.mu.Lock()
				defer s.mu.Unlock()
				r.readers--
				if r.readers > 0 {
					return
				}
				if byKey := s.refusals[r.typ]; byKey != nil {
					delete(byKey, r.key)
					if len(byKey) == 0 {
						delete(s.refusals, r.typ)
					}
				}
			})
		},
	}
}

func refusedAlone(err error) Taken {
	return Taken{
		Kind:  HeldOutcomeRefused,
		Error: err,
		Fresh: true,
		Give:  func() {},
	}
}

func namesNoFollowedMember(err error) bool {
	ce, ok := data.IsChordError(err)
	return ok && ce.Code == data.CodeInvalid && ce.Reason == data.ReasonMember
}

func (s *HeldStore) followAlsoLocked(entry *heldEntry, follow *FollowSpec) error {
	if entry.all {
		if !follow.All {
			lease, err := host.FollowMembers(entry.ref, follow.Members)
			if err != nil {
				return err
			}
			lease()
		}
		return nil
	}
	if follow.All {
		lease, err := host.FollowAllMembers(entry.ref)
		if err != nil {
			return err
		}
		if entry.lease != nil {
			entry.lease()
		}
		entry.lease = lease
		entry.all = true
		entry.followed = nil
		return nil
	}
	allPresent := entry.followed != nil
	if allPresent {
		for _, m := range follow.Members {
			if !entry.followed[m] {
				allPresent = false
				break
			}
		}
	}
	if allPresent {
		return nil
	}
	union := make(map[string]bool, len(entry.followed)+len(follow.Members))
	for m := range entry.followed {
		union[m] = true
	}
	for _, m := range follow.Members {
		union[m] = true
	}
	list := make([]string, 0, len(union))
	for m := range union {
		list = append(list, m)
	}
	sort.Strings(list)
	lease, err := host.FollowMembers(entry.ref, list)
	if err != nil {
		return err
	}
	if entry.lease != nil {
		entry.lease()
	}
	entry.lease = lease
	entry.followed = union
	return nil
}

func (s *HeldStore) useLocked(entry *heldEntry) {
	entry.users++
	if entry.timer != nil {
		entry.timer.Stop()
		entry.timer = nil
	}
	s.removeLingeringLocked(entry)
}

func (s *HeldStore) unuse(entry *heldEntry) {
	s.mu.Lock()
	entry.users--
	if entry.users > 0 {
		s.mu.Unlock()
		return
	}
	if entry.ref.State().Value().Kind == host.RefStateEnded || s.currentLocked(entry) != entry {
		s.forgetLocked(entry)
		s.mu.Unlock()
		entry.ref.Release()
		return
	}
	s.lingerSeq++
	seq := s.lingerSeq
	entry.lingerID = seq
	entry.timer = time.AfterFunc(s.opts.Linger, func() {
		s.releaseIfCurrent(entry, seq)
	})
	s.lingering = append(s.lingering, entry)

	var evicted *heldEntry
	if len(s.lingering) > s.opts.Cap {
		evicted = s.lingering[0]
		s.forgetLocked(evicted)
	}
	s.mu.Unlock()

	if evicted != nil {
		evicted.ref.Release()
	}
}

func (s *HeldStore) releaseIfCurrent(entry *heldEntry, seq uint64) {
	s.mu.Lock()
	if entry.lingerID != seq || entry.users > 0 {
		s.mu.Unlock()
		return
	}
	s.forgetLocked(entry)
	s.mu.Unlock()
	entry.ref.Release()
}

func (s *HeldStore) followStateLocked(entry *heldEntry, watchCtx context.Context) {
	handle, err := entry.ref.State().Watch(watchCtx)
	if err != nil {
		return
	}
	ended := func() {
		s.mu.Lock()
		if s.currentLocked(entry) != entry {
			s.mu.Unlock()
			return
		}
		release := entry.users == 0
		s.forgetLocked(entry)
		s.mu.Unlock()
		if release {
			entry.ref.Release()
		}
	}
	if st := handle.Value(); st != nil && st.Kind == host.RefStateEnded {
		go ended()
		return
	}
	handle.Start(func(_ context.Context, call chord.NativeWatchCall[*host.RefState]) error {
		if call.Kind == chord.WatchCallValue && call.Value != nil && call.Value.Kind == host.RefStateEnded {
			go ended()
		}
		return nil
	})
	go func() {
		select {
		case <-handle.Closed():
			if watchCtx.Err() == nil {
				ended()
			}
		case <-watchCtx.Done():
			_, _ = handle.Stop()
		}
	}()
}

func (s *HeldStore) currentLocked(entry *heldEntry) *heldEntry {
	byKey := s.entries[entry.typ]
	if byKey == nil {
		return nil
	}
	return byKey[entry.key]
}

func (s *HeldStore) removeLingeringLocked(entry *heldEntry) {
	for i, candidate := range s.lingering {
		if candidate == entry {
			s.lingering = append(s.lingering[:i], s.lingering[i+1:]...)
			return
		}
	}
}

func (s *HeldStore) forgetLocked(entry *heldEntry) {
	if entry.cancel != nil {
		entry.cancel()
	}
	if entry.timer != nil {
		entry.timer.Stop()
		entry.timer = nil
	}
	entry.lease = nil
	s.removeLingeringLocked(entry)
	byKey := s.entries[entry.typ]
	if byKey == nil || byKey[entry.key] != entry {
		return
	}
	delete(byKey, entry.key)
	if len(byKey) == 0 {
		delete(s.entries, entry.typ)
	}
}

// FollowKey returns a canonical string key for follow.
func FollowKey(follow *FollowSpec) string {
	if follow == nil {
		return ""
	}
	if follow.All {
		return "\x00all"
	}
	return strings.Join(follow.Members, "\x00")
}

// ParamsKey returns a deterministic JSON key for flat params sorted by key.
func ParamsKey(params map[string]any) (string, error) {
	if params == nil {
		return "[]", nil
	}
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	entries := make([][2]any, 0, len(keys))
	for _, k := range keys {
		entries = append(entries, [2]any{k, params[k]})
	}
	b, err := json.Marshal(entries)
	if err != nil {
		return "", errors.New("roamapi: marshal params key: " + err.Error())
	}
	return string(b), nil
}
