package transcript

// The transcript's text reveals (pure state tracking; apps/p4/plugins/transcript/reveals.ts): text that arrives while
// the reader watches, an answer or the thought below a run's line, is written in letter by letter; text that was there
// before shows at once.

// RevealFrom describes where a reveal starts when first shown.
type RevealFrom string

const (
	RevealFromStart RevealFrom = "start"
	RevealFromNow   RevealFrom = "now"
)

// TextRevealHandle models Elanor's TextRevealHandle state tracked per reveal.
type TextRevealHandle struct {
	Revealing bool
}

// Reveal is a text's reveal: its handle, and where it starts when first mounted.
type Reveal struct {
	Handle *TextRevealHandle
	From   RevealFrom
}

// Reveals tracks the text reveals of one shown conversation.
type Reveals struct {
	// Whole is a handle whose text shows whole: what a row without a reveal of its own reads.
	Whole     *TextRevealHandle
	there     map[string]bool
	reveals   map[string]*Reveal
	writing   map[string]bool
	listeners map[int]func()
	nextSubID int
	last      string
	hasLast   bool
}

// NewReveals creates a Reveals tracker for a conversation whose keys `there` were present as it opened.
func NewReveals(there map[string]bool) *Reveals {
	copied := make(map[string]bool, len(there))
	for k, v := range there {
		if v {
			copied[k] = true
		}
	}
	return &Reveals{
		Whole:     &TextRevealHandle{Revealing: false},
		there:     copied,
		reveals:   make(map[string]*Reveal),
		writing:   make(map[string]bool),
		listeners: make(map[int]func()),
	}
}

// Of returns text `key`'s reveal, creating it at first ask: "now" if present when opened, else "start".
func (r *Reveals) Of(key string) *Reveal {
	if rev, ok := r.reveals[key]; ok {
		return rev
	}
	from := RevealFromStart
	if r.there[key] {
		from = RevealFromNow
	}
	rev := &Reveal{Handle: &TextRevealHandle{Revealing: true}, From: from}
	r.reveals[key] = rev
	return rev
}

// Kept returns text `key`'s reveal if it already has one, or nil.
func (r *Reveals) Kept(key string) *Reveal {
	return r.reveals[key]
}

// Arrived updates reveals for the current committed rows: an answer added at their end since the last call gets a
// reveal (also one that came whole). Rows loaded above or when the last seen row is gone add none.
func (r *Reveals) Arrived(rows []*Row) {
	last := r.last
	hadLast := r.hasLast
	if len(rows) > 0 {
		r.last = rows[len(rows)-1].Key
		r.hasLast = true
	} else {
		r.last = ""
		r.hasLast = false
	}
	if !hadLast || (r.hasLast && last == r.last) {
		return
	}
	from := len(rows) - 1
	for from >= 0 && rows[from].Key != last {
		from--
	}
	if from < 0 {
		return
	}
	for _, row := range rows[from+1:] {
		if row.Kind == RowAnswer {
			r.Of(row.Key)
		}
	}
}

// Writing marks text `key` as currently being written on screen or no longer, notifying subscribers on change.
func (r *Reveals) Writing(key string, writing bool) {
	if r.writing[key] == writing {
		return
	}
	if writing {
		r.writing[key] = true
	} else {
		delete(r.writing, key)
	}
	for _, listener := range r.listeners {
		listener()
	}
}

// Subscribe follows whether any text on screen is being written, returning an unsubscribe function.
func (r *Reveals) Subscribe(listener func()) func() {
	id := r.nextSubID
	r.nextSubID++
	r.listeners[id] = listener
	return func() {
		delete(r.listeners, id)
	}
}

// AnyWriting reports whether any text on screen is still being written.
func (r *Reveals) AnyWriting() bool {
	return len(r.writing) > 0
}

// OpenedTexts returns the keys present as the transcript opens on committed `rows` and streaming `answer`:
// the streaming answer's words and thought, and the thoughts of the last activity run.
func OpenedTexts(rows []*Row, answer *AssistantMessage) map[string]bool {
	there := make(map[string]bool)
	if answer != nil {
		there[AnswerKey(answer.Timestamp)] = true
		there[ThoughtID(answer.Timestamp)] = true
	}
	if len(rows) > 0 {
		last := rows[len(rows)-1]
		if last != nil && last.Kind == RowActivity {
			for _, step := range last.Steps {
				if step.Kind == StepThought {
					there[StepID(step)] = true
				}
			}
		}
	}
	return there
}
