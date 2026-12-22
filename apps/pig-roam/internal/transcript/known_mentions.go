// Package transcript ports the non-hook store in apps/p4/plugins/transcript/known-mentions.ts:
// KnownMentions keeps a shown conversation's mentions known by label (people and input mentions),
// preserving pointer identity when unchanged so consumers only re-render on actual changes.
package transcript

import (
	"reflect"
	"slices"
	"sync"
)

// KnownMentionPerson is a session person as known-mentions reads them (person id and display name).
type KnownMentionPerson struct {
	Person string
	Name   string
}

// KnownMentionItem is a mention an answer may name by label.
type KnownMentionItem struct {
	Type    string
	Subject any
	Label   string
}

// KnownMentionLabels indexes known mentions by label and lists labels longest-first.
type KnownMentionLabels struct {
	ByLabel map[string]KnownMentionItem
	Labels  []string
}

// NoKnownMentionLabels is the shared empty labels instance.
var NoKnownMentionLabels = &KnownMentionLabels{
	ByLabel: map[string]KnownMentionItem{},
	Labels:  nil,
}

// KnownMentions holds a shown conversation's mentions known by label.
type KnownMentions struct {
	Where MentionWhere

	mu        sync.Mutex
	labels    *KnownMentionLabels
	people    []KnownMentionPerson
	mentions  []KnownMentionItem
	nextSubID uint64
	followers map[uint64]func()
}

// NewKnownMentions creates a KnownMentions store for where, initialized to NoKnownMentionLabels.
func NewKnownMentions(where MentionWhere) *KnownMentions {
	return &KnownMentions{
		Where:     where,
		labels:    NoKnownMentionLabels,
		followers: make(map[uint64]func()),
	}
}

// Labels returns the current KnownMentionLabels pointer (unchanged until Update modifies it).
func (k *KnownMentions) Labels() *KnownMentionLabels {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.labels
}

// Subscribe registers changed to be called when Labels changes, returning an unsubscribe func.
func (k *KnownMentions) Subscribe(changed func()) func() {
	k.mu.Lock()
	k.nextSubID++
	id := k.nextSubID
	k.followers[id] = changed
	k.mu.Unlock()
	return func() {
		k.mu.Lock()
		delete(k.followers, id)
		k.mu.Unlock()
	}
}

// Update replaces people and mentions, recomputing Labels and notifying followers only if changed.
func (k *KnownMentions) Update(people []KnownMentionPerson, mentions []KnownMentionItem) {
	k.mu.Lock()
	if kmSamePeople(people, k.people) && kmSameMentions(mentions, k.mentions) {
		k.mu.Unlock()
		return
	}
	k.people = slices.Clone(people)
	k.mentions = slices.Clone(mentions)
	before := k.labels
	if len(people) == 0 && len(mentions) == 0 {
		k.labels = NoKnownMentionLabels
	} else {
		k.labels = kmBuildLabels(people, mentions)
	}
	var notify []func()
	if k.labels != before {
		notify = make([]func(), 0, len(k.followers))
		for _, fn := range k.followers {
			notify = append(notify, fn)
		}
	}
	k.mu.Unlock()
	for _, fn := range notify {
		fn()
	}
}

func kmSamePeople(a, b []KnownMentionPerson) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func kmSameMentions(a, b []KnownMentionItem) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Type != b[i].Type || a[i].Label != b[i].Label || !reflect.DeepEqual(a[i].Subject, b[i].Subject) {
			return false
		}
	}
	return true
}

func kmBuildLabels(people []KnownMentionPerson, mentions []KnownMentionItem) *KnownMentionLabels {
	byLabel := make(map[string]KnownMentionItem, len(people)+len(mentions))
	order := make([]string, 0, len(people)+len(mentions))
	put := func(label string, item KnownMentionItem) {
		if _, exists := byLabel[label]; !exists {
			order = append(order, label)
		}
		byLabel[label] = item
	}
	for _, p := range people {
		put(p.Name, KnownMentionItem{
			Type:    PartyMentionName,
			Subject: map[string]any{"kind": "person", "person": p.Person},
			Label:   p.Name,
		})
	}
	for _, m := range mentions {
		put(m.Label, KnownMentionItem{
			Type:    m.Type,
			Subject: m.Subject,
			Label:   m.Label,
		})
	}
	slices.SortStableFunc(order, func(a, b string) int {
		return len(b) - len(a)
	})
	return &KnownMentionLabels{
		ByLabel: byLabel,
		Labels:  order,
	}
}
