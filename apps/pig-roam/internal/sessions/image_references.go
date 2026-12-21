package sessions

import (
	"encoding/base64"
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/delta"
)

// ImageRef identifies where an image's raw bytes live: inside a committed entry's
// model message or inside a queued inbox input.
// Upstream: apps/p4/plugins/sessions/contract.ts:406-412.
type ImageRef struct {
	Kind    string `json:"kind"`              // "entry" | "queued"
	Entry   int64  `json:"entry,omitempty"`   // when kind == "entry"
	Message int    `json:"message,omitempty"` // when kind == "entry"
	Item    int64  `json:"item,omitempty"`    // when kind == "queued"
	Part    int    `json:"part"`
}

func (r ImageRef) toJSON() *delta.JsonObject {
	if r.Kind == "entry" {
		return delta.JsonObjectOf(
			"kind", "entry",
			"entry", r.Entry,
			"message", r.Message,
			"part", r.Part,
		)
	}
	return delta.JsonObjectOf(
		"kind", "queued",
		"item", r.Item,
		"part", r.Part,
	)
}

// ParseImageRef decodes an ImageRef from a JSON object.
func ParseImageRef(v delta.JsonValue) (ImageRef, error) {
	obj, ok := v.(*delta.JsonObject)
	if !ok || obj == nil {
		return ImageRef{}, fmt.Errorf("invalid args: expected ImageRef object")
	}
	kind := jsonStr(obj, "kind")
	part := int(jsonInt64(obj, "part"))
	switch kind {
	case "entry":
		return ImageRef{
			Kind:    "entry",
			Entry:   jsonInt64(obj, "entry"),
			Message: int(jsonInt64(obj, "message")),
			Part:    part,
		}, nil
	case "queued":
		return ImageRef{
			Kind: "queued",
			Item: jsonInt64(obj, "item"),
			Part: part,
		}, nil
	default:
		return ImageRef{}, fmt.Errorf("invalid args: unknown ImageRef kind %q", kind)
	}
}

// ImageReference replaces inline image parts `{ type: "image", data, mimeType }`
// on the wire with a lightweight reference + header-decoded pixel dimensions.
// Upstream: apps/p4/plugins/sessions/contract.ts:418-424.
type ImageReference struct {
	Type     string   `json:"type"` // "image"
	MimeType string   `json:"mimeType"`
	Ref      ImageRef `json:"ref"`
	Width    *int     `json:"width"`
	Height   *int     `json:"height"`
}

func (r ImageReference) toJSON() *delta.JsonObject {
	var w, h any
	if r.Width != nil {
		w = *r.Width
	}
	if r.Height != nil {
		h = *r.Height
	}
	return delta.JsonObjectOf(
		"type", "image",
		"mimeType", r.MimeType,
		"ref", r.Ref.toJSON(),
		"width", w,
		"height", h,
	)
}

// ViewMapper maps a Durable ConversationView (as *delta.JsonObject) so that
// inline images in entries and queued inbox items become ImageReferences, context
// edits are stripped from entries, and queued writes keep only `{id, mode}`.
// Unchanged entries and inbox objects are cached across views.
//
// Upstream: apps/p4/plugins/sessions/image-references.ts:30-135.
type ViewMapper struct {
	entryCache    map[any]delta.JsonValue // keyed by *delta.JsonObject pointer
	lastEntries   []any
	mappedEntries []any
	hasEntries    bool
	lastInbox     any
	mappedInbox   any
	hasInbox      bool
}

// NewViewMapper creates a ViewMapper whose cache lives for one conversation observer.
func NewViewMapper() *ViewMapper {
	return &ViewMapper{
		entryCache: make(map[any]delta.JsonValue),
	}
}

// Map transforms a conversation view object.
func (m *ViewMapper) Map(view *delta.JsonObject) *delta.JsonObject {
	if view == nil {
		return nil
	}
	rawEntries, _ := view.Value("entries").([]any)
	if !m.hasEntries || !sameSliceHeader(rawEntries, m.lastEntries) {
		m.lastEntries = rawEntries
		m.hasEntries = true
		nextCache := make(map[any]delta.JsonValue, len(rawEntries))
		mapped := make([]any, len(rawEntries))
		for i, item := range rawEntries {
			if obj, ok := item.(*delta.JsonObject); ok && obj != nil {
				if cached, hit := m.entryCache[obj]; hit {
					mapped[i] = cached
					nextCache[obj] = cached
					continue
				}
				shown := ShownEntry(obj)
				mapped[i] = shown
				nextCache[obj] = shown
			} else {
				mapped[i] = item
			}
		}
		m.entryCache = nextCache
		m.mappedEntries = mapped
	}

	docs, _ := view.Value("docs").(*delta.JsonObject)
	var inbox any
	if docs != nil {
		inbox = docs.Value("pi.inbox")
	}
	if !m.hasInbox || inbox != m.lastInbox {
		m.lastInbox = inbox
		m.hasInbox = true
		if inboxObj, ok := inbox.(*delta.JsonObject); ok && inboxObj != nil {
			m.mappedInbox = shownInbox(inboxObj)
		} else {
			m.mappedInbox = inbox
		}
	}

	outDocs := docs
	if docs != nil && m.mappedInbox != inbox {
		outDocs = cloneJSONObject(docs)
		outDocs.Set("pi.inbox", m.mappedInbox)
	}

	out := cloneJSONObject(view)
	out.Set("entries", m.mappedEntries)
	if outDocs != nil {
		out.Set("docs", outDocs)
	}
	return out
}

func sameSliceHeader(a, b []any) bool {
	if len(a) != len(b) {
		return false
	}
	if len(a) == 0 {
		return (a == nil) == (b == nil)
	}
	return &a[0] == &b[0]
}

// ShownEntry returns entry with inline image parts replaced by ImageReferences
// and its `edits` field stripped. If entry has neither images nor `edits`,
// entry itself is returned unchanged.
//
// Upstream: apps/p4/plugins/sessions/image-references.ts:64-88.
func ShownEntry(entry *delta.JsonObject) *delta.JsonObject {
	if entry == nil {
		return nil
	}
	model, _ := entry.Value("model").([]any)
	images := false
	for _, msg := range model {
		if msgObj, ok := msg.(*delta.JsonObject); ok && msgObj != nil {
			if hasImageContent(msgObj.Value("content")) {
				images = true
				break
			}
		}
	}
	_, hasEdits := entry.Get("edits")
	if !images && !hasEdits {
		return entry
	}
	kept := cloneJSONObjectWithout(entry, "edits")
	if !images {
		return kept
	}
	entryID := jsonInt64(entry, "id")
	newModel := make([]any, len(model))
	for msgIdx, msg := range model {
		msgObj, ok := msg.(*delta.JsonObject)
		if !ok || msgObj == nil || !hasImageContent(msgObj.Value("content")) {
			newModel[msgIdx] = msg
			continue
		}
		parts, _ := msgObj.Value("content").([]any)
		msgCopy := cloneJSONObject(msgObj)
		msgCopy.Set("content", shownParts(parts, func(partIdx int) ImageRef {
			return ImageRef{
				Kind:    "entry",
				Entry:   entryID,
				Message: msgIdx,
				Part:    partIdx,
			}
		}))
		newModel[msgIdx] = msgCopy
	}
	kept.Set("model", newModel)
	return kept
}

func shownInbox(inbox *delta.JsonObject) *delta.JsonObject {
	items, _ := inbox.Value("items").([]any)
	if len(items) == 0 {
		return inbox
	}
	needsChange := false
	for _, item := range items {
		obj, ok := item.(*delta.JsonObject)
		if !ok || obj == nil {
			continue
		}
		if jsonStr(obj, "mode") == "write" || hasImageContent(obj.Value("content")) {
			needsChange = true
			break
		}
	}
	if !needsChange {
		return inbox
	}
	newItems := make([]any, len(items))
	for i, item := range items {
		obj, ok := item.(*delta.JsonObject)
		if !ok || obj == nil {
			newItems[i] = item
			continue
		}
		if jsonStr(obj, "mode") == "write" {
			newItems[i] = delta.JsonObjectOf(
				"id", obj.Value("id"),
				"mode", "write",
			)
			continue
		}
		newItems[i] = shownQueued(obj)
	}
	out := cloneJSONObject(inbox)
	out.Set("items", newItems)
	return out
}

func shownQueued(item *delta.JsonObject) *delta.JsonObject {
	if !hasImageContent(item.Value("content")) {
		return item
	}
	itemID := jsonInt64(item, "id")
	parts, _ := item.Value("content").([]any)
	out := cloneJSONObject(item)
	out.Set("content", shownParts(parts, func(partIdx int) ImageRef {
		return ImageRef{
			Kind: "queued",
			Item: itemID,
			Part: partIdx,
		}
	}))
	return out
}

func shownParts(parts []any, refOf func(part int) ImageRef) []any {
	out := make([]any, len(parts))
	for i, raw := range parts {
		part, ok := raw.(*delta.JsonObject)
		if !ok || part == nil || jsonStr(part, "type") != "image" {
			out[i] = raw
			continue
		}
		data := jsonStr(part, "data")
		mimeType := jsonStr(part, "mimeType")
		var w, h *int
		if dims, ok := ImageSize(data, mimeType); ok {
			wv, hv := dims.Width, dims.Height
			w, h = &wv, &hv
		}
		ref := ImageReference{
			Type:     "image",
			MimeType: mimeType,
			Ref:      refOf(i),
			Width:    w,
			Height:   h,
		}
		out[i] = ref.toJSON()
	}
	return out
}

func hasImageContent(content any) bool {
	parts, ok := content.([]any)
	if !ok {
		return false
	}
	for _, raw := range parts {
		if part, ok := raw.(*delta.JsonObject); ok && part != nil && jsonStr(part, "type") == "image" {
			return true
		}
	}
	return false
}

// EntryContent extracts the `content` field of the model message named by ref in entry.
// Upstream: apps/p4/plugins/sessions/image-references.ts:98-100.
func EntryContent(entry *delta.JsonObject, ref ImageRef) any {
	if entry == nil || ref.Kind != "entry" {
		return nil
	}
	model, _ := entry.Value("model").([]any)
	if ref.Message < 0 || ref.Message >= len(model) {
		return nil
	}
	msg, _ := model[ref.Message].(*delta.JsonObject)
	if msg == nil {
		return nil
	}
	return msg.Value("content")
}

// QueuedContent extracts the `content` field of queued input `item` from a raw ConversationView's `pi.inbox` doc.
// Upstream: apps/p4/plugins/sessions/agent-conversation.ts:140-145.
func QueuedContent(view *delta.JsonObject, item int64) any {
	if view == nil {
		return nil
	}
	docs, _ := view.Value("docs").(*delta.JsonObject)
	if docs == nil {
		return nil
	}
	inbox, _ := docs.Value("pi.inbox").(*delta.JsonObject)
	if inbox == nil {
		return nil
	}
	items, _ := inbox.Value("items").([]any)
	for _, raw := range items {
		obj, ok := raw.(*delta.JsonObject)
		if ok && obj != nil && jsonInt64(obj, "id") == item {
			return obj.Value("content")
		}
	}
	return nil
}

// ImageBytes decodes the raw bytes of the image part at index `part` in `content`.
// Returns an invalid-args error if there is no image at that index.
// Upstream: apps/p4/plugins/sessions/image-references.ts:91-95.
func ImageBytes(content any, part int) ([]byte, error) {
	parts, ok := content.([]any)
	if !ok || part < 0 || part >= len(parts) {
		return nil, invalidArgs("sessions: no image there")
	}
	obj, ok := parts[part].(*delta.JsonObject)
	if !ok || obj == nil || jsonStr(obj, "type") != "image" {
		return nil, invalidArgs("sessions: no image there")
	}
	b64 := jsonStr(obj, "data")
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		raw, err = base64.RawStdEncoding.DecodeString(b64)
		if err != nil {
			return nil, invalidArgs("sessions: no image there")
		}
	}
	return raw, nil
}
