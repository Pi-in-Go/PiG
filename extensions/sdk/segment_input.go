package sdk

import "github.com/Pi-in-Go/PiG/extensions/sdk/json"

// A missing images field keeps the previous value; an explicit empty array clears it, even when followed by a text-only transform.
type segmentTransform struct {
	Action string          `json:"action"`
	Text   string          `json:"text"`
	Images *[]ImageContent `json:"images,omitempty"`
}

// advanceInput folds only ordinary transforms. Anything else goes through the runner's decoder, after the transforms already observed.
func (s *eventSegment) advanceInput(raw json.RawMessage) bool {
	var result struct {
		Action string          `json:"action"`
		Text   *string         `json:"text"`
		Images *[]ImageContent `json:"images"`
	}
	prior, _ := s.reply.Result.(*segmentTransform)
	if unmarshalFrameMember(raw, &result) == nil {
		switch result.Action {
		case "continue":
			return true
		case "handled":
			s.reply.Result = raw
			return false
		case "transform":
			if result.Text != nil {
				next := segmentTransform{Action: "transform"}
				if prior != nil {
					next = *prior
				}
				next.Text = *result.Text
				s.reply.Result = &next
				s.payload.master["text"] = next.Text
				if result.Images != nil {
					next.Images = result.Images
					s.replaceImages(*result.Images)
				}
				return true
			}
		}
	}
	s.reply.Prefix = prior
	s.reply.Result = raw
	return false
}

// Rebuild the wire object only when the image list changes. The next handler sees the host's ImageContent fields, not the handler's extra keys or pointers, and ObjectKeys sees the host's order.
func (s *eventSegment) replaceImages(images []ImageContent) {
	data := s.payload.master
	input := struct {
		Type              any            `json:"type"`
		Text              any            `json:"text"`
		Images            []ImageContent `json:"images,omitempty"` //portlint:allow emptydrop the input passed to the next handler omits an empty image list
		Source            any            `json:"source"`
		StreamingBehavior any            `json:"streamingBehavior,omitempty"`
	}{data["type"], data["text"], images, data["source"], data["streamingBehavior"]}
	raw, _ := json.MarshalJS(input)
	s.payload.master, s.payload.order, _ = unmarshalFrameObject(raw)
}
