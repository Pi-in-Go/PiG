// SPDX-License-Identifier: MIT
package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
)

var errTrailingJSON = errors.New("unexpected trailing data after JSON value")

// decodeSingleJSON decodes exactly one JSON value from dec and rejects any trailing non-whitespace tokens.
// When allowEmpty is true, an empty input (io.EOF on the first decode) succeeds and leaves dst unchanged.
func decodeSingleJSON(dec *json.Decoder, dst any, allowEmpty bool) error {
	if err := dec.Decode(dst); err != nil {
		if allowEmpty && errors.Is(err, io.EOF) {
			return nil
		}
		return err
	}
	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err != nil {
			return err
		}
		return errTrailingJSON
	}
	return nil
}

// decodeJSON reads a required single JSON body up to limit bytes, rejecting trailing tokens.
// On failure it writes the HTTP error response and returns false.
func decodeJSON(w http.ResponseWriter, r *http.Request, limit int64, dst any) bool {
	if r.Body == nil {
		writeDecodeError(w, io.EOF)
		return false
	}
	if err := decodeSingleJSON(json.NewDecoder(http.MaxBytesReader(w, r.Body, limit)), dst, false); err != nil {
		writeDecodeError(w, err)
		return false
	}
	return true
}

// decodeOptional reads a JSON body that may be absent. It answers the request and returns false when a body is there but
// unreadable or contains trailing data: its fields must not silently take their defaults.
func decodeOptional(w http.ResponseWriter, r *http.Request, limit int64, dst any) bool {
	if r.Body == nil {
		return true
	}
	if err := decodeSingleJSON(json.NewDecoder(http.MaxBytesReader(w, r.Body, limit)), dst, true); err != nil {
		writeDecodeError(w, err)
		return false
	}
	return true
}

// writeDecodeError answers a body that did not decode: 413 when it was cut off at its limit, 400 otherwise.
func writeDecodeError(w http.ResponseWriter, err error) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeJSONError(w, http.StatusRequestEntityTooLarge, "request body too large")
		return
	}
	writeJSONError(w, http.StatusBadRequest, "invalid json request body")
}

// writeError answers with err. A server error says why without the local paths and addresses in it; the owner's log
// keeps the whole text.
func (s *Server) writeError(w http.ResponseWriter, status int, err error) {
	if status < http.StatusInternalServerError {
		writeJSONError(w, status, err.Error())
		return
	}
	s.recordLog("error", "server", err.Error())
	writeJSONError(w, status, redactInternal(err.Error()))
}

// A URL, an absolute path of at least two segments (POSIX or Windows), or a loopback address.
var internalDetail = regexp.MustCompile(`https?://[^\s"']*[^\s"':,]|(?:^|[\s"'(=])((?:/[^/\s"':]+){2,}/?|[A-Za-z]:\\[^\s"':]+)|(?:127\.0\.0\.1|\[::1\]|localhost):\d+`)

func redactInternal(msg string) string {
	return internalDetail.ReplaceAllStringFunc(msg, func(hit string) string {
		switch hit[0] {
		case ' ', '\t', '\n', '"', '\'', '(', '=':
			return hit[:1] + "…"
		}
		return "…"
	})
}
