package subprocess

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"io"
	"strconv"
	"sync"
)

// responseFrame owns a reply and its short result until the dispatcher calls
// releaseResponse. A caller that keeps the reply simply leaves it to the GC.
type responseFrame struct {
	env     Envelope
	payload ResponsePayload
	result  [64]byte
}

var responseFrames sync.Pool

// releaseResponse returns the envelope of a response to the pool when the read loop made it from a pooled frame. The caller no longer reads the envelope, its payload or its result: a short result lives in the frame.
func releaseResponse(resp *Envelope) {
	if resp == nil || resp.pooled == nil {
		return
	}
	frame := resp.pooled
	*frame = responseFrame{}
	responseFrames.Put(frame)
}

// inboundDecoder belongs to one read loop. jsontext reads directly from a
// bytes.Buffer; reset both after each frame so neither pins the input while
// the connection is idle.
type inboundDecoder struct {
	input bytes.Buffer
	dec   jsontext.Decoder
}

func (d *inboundDecoder) decode(c *Conn, data []byte) (*Envelope, error) {
	d.input = *bytes.NewBuffer(data)
	d.dec.Reset(&d.input, jsontext.AllowDuplicateNames(true))
	resp := d.response(c, data)
	d.input = bytes.Buffer{}
	d.dec.Reset(&d.input)
	if resp != nil {
		return resp, nil
	}
	var env Envelope
	if err := decodeEnvelope(data, &env); err != nil {
		return nil, err
	}
	return &env, nil
}

// response decodes the common result-only reply into pooled storage. Anything
// else, including repeated envelope fields, errors, lone surrogates and syntax
// errors, goes through decodeEnvelope for the full protocol semantics.
func (d *inboundDecoder) response(c *Conn, data []byte) *Envelope {
	if !d.take('{') {
		return nil
	}
	var id string
	var result []byte
	var typed, payload bool
	for {
		key, err := d.dec.ReadToken()
		if err != nil {
			return nil
		}
		if key.Kind() == '}' {
			break
		}
		switch key.String() {
		case "type":
			if typed || !d.takeString(MsgResponse) {
				return nil
			}
			typed = true
		case "id":
			value, err := d.dec.ReadToken()
			if err != nil || id != "" || value.Kind() != '"' {
				return nil
			}
			id = c.internRequestID(value)
			if id == "" {
				return nil
			}
		case "response":
			if payload || !d.take('{') {
				return nil
			}
			if d.dec.PeekKind() != '}' {
				if !d.takeString("result") {
					return nil
				}
				raw, err := d.dec.ReadValue()
				if err != nil {
					return nil
				}
				// ReadValue expires at the next token. Keep the span in the
				// original frame and copy only after validating the whole reply.
				end := int(d.dec.InputOffset())
				result = data[end-len(raw) : end]
			}
			if !d.take('}') {
				return nil
			}
			payload = true
		default:
			return nil
		}
	}
	if !typed || !payload || id == "" {
		return nil
	}
	if _, err := d.dec.ReadToken(); !errors.Is(err, io.EOF) {
		return nil
	}
	return pooledResponse(id, result)
}

func (d *inboundDecoder) take(kind jsontext.Kind) bool {
	t, err := d.dec.ReadToken()
	return err == nil && t.Kind() == kind
}

func (d *inboundDecoder) takeString(s string) bool {
	t, err := d.dec.ReadToken()
	return err == nil && t.Kind() == '"' && t.String() == s
}

// pooledResponse returns the envelope of a parsed response frame for the request named id, holding result.
func pooledResponse(id string, result []byte) *Envelope {
	frame, _ := responseFrames.Get().(*responseFrame)
	if frame == nil {
		frame = new(responseFrame)
	}
	frame.env = Envelope{Type: MsgResponse, ID: id, Response: &frame.payload, pooled: frame}
	switch {
	case len(result) == 0:
	case len(result) <= len(frame.result):
		frame.payload.Result = frame.result[:copy(frame.result[:], result)]
	default:
		frame.payload.Result = bytes.Clone(result)
	}
	return &frame.env
}

// internRequestID reuses the spelling of an ID in the connection's current
// chunk. The temporary token string need not escape on a hit.
func (c *Conn) internRequestID(token jsontext.Token) string {
	if chunk := c.idChunk.Load(); chunk != nil {
		if id := token.String(); len(id) > 1 && id[0] == 'r' {
			n, err := strconv.ParseUint(id[1:], 10, 64)
			if at := n - chunk.first; err == nil && at < idChunkSize && chunk.ids[at] == id {
				return chunk.ids[at]
			}
		}
	}
	return token.String()
}
