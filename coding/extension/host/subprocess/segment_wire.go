package subprocess

import (
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"

	"github.com/Pi-in-Go/PiG/coding/extension/internal/eventsegment"
	"github.com/Pi-in-Go/PiG/extensions/sdk/json"
)

// The ordered list contains only routing information. The array position
// identifies the callback even when two handlers share a connection.
type segmentDispatch []eventsegment.Step

// ref returns the request field for steps: nil without a tail, so only a segmented request allocates for it.
func (steps segmentDispatch) ref() *segmentDispatch {
	if len(steps) == 0 {
		return nil
	}
	tail := steps
	return &tail
}

func (steps segmentDispatch) MarshalJSONTo(enc *jsontext.Encoder) error {
	if err := enc.WriteToken(jsontext.BeginArray); err != nil {
		return err
	}
	for _, step := range steps {
		if err := enc.WriteToken(jsontext.BeginArray); err != nil {
			return err
		}
		if err := enc.WriteToken(jsontext.Uint(uint64(step.Route.Stream))); err != nil {
			return err
		}
		if err := enc.WriteToken(jsontext.Int(int64(step.Route.HandlerID))); err != nil {
			return err
		}
		if err := enc.WriteToken(jsontext.EndArray); err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndArray)
}

// The SDK's surrogate-preserving fallback and physical observers use the
// byte-oriented JSON interfaces. The pair contains numbers only.
func (steps segmentDispatch) MarshalJSON() ([]byte, error) { return jsonv2.Marshal(steps) }

func (steps *segmentDispatch) UnmarshalJSON(data []byte) error {
	var pairs [][2]int
	if err := jsonv2.Unmarshal(data, &pairs); err != nil {
		return err
	}
	*steps = make(segmentDispatch, len(pairs))
	for i, p := range pairs {
		if p[0] < 1 || p[0] > int(cellIDMask) {
			return errors.New("invalid segment stream")
		}
		(*steps)[i].Route = &eventsegment.Route{Stream: uint32(p[0]), HandlerID: p[1]}
	}
	return nil
}

type segmentReply struct {
	Taken  int
	Result json.RawMessage
	Prefix json.RawMessage
}

// Preserve raw results (including isolated UTF-16 units) for the ordinary
// event decoder. ReadValue's storage expires on the next decoder operation.
func (r *segmentReply) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if dec.PeekKind() != '{' {
		return errors.New("expected segment reply object")
	}
	if _, err := dec.ReadToken(); err != nil {
		return err
	}
	for dec.PeekKind() != '}' {
		key, err := dec.ReadToken()
		if err != nil {
			return err
		}
		switch key.String() {
		case "taken":
			if dec.PeekKind() != '0' {
				return errors.New("expected integer segment count")
			}
			token, err := dec.ReadToken()
			if err != nil {
				return err
			}
			n, err := token.Int()
			if err != nil || n <= 0 || int64(int(n)) != n {
				return errors.New("invalid segment count")
			}
			r.Taken = int(n)
		case "result", "prefix":
			target := &r.Result
			if key.String() == "prefix" {
				target = &r.Prefix
			}
			value, err := dec.ReadValue()
			if err != nil {
				return err
			}
			*target = append((*target)[:0], value...)
		default:
			if err := dec.SkipValue(); err != nil {
				return err
			}
		}
	}
	_, err := dec.ReadToken()
	return err
}
