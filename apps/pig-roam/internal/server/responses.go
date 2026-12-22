// SPDX-License-Identifier: MIT
package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
)

// decodeOptional reads a JSON body that may be absent. It answers the request and returns false when a body is there but
// unreadable: its fields must not silently take their defaults.
func decodeOptional(w http.ResponseWriter, r *http.Request, limit int64, dst any) bool {
	if r.Body == nil {
		return true
	}
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit)).Decode(dst)
	if err == nil || errors.Is(err, io.EOF) {
		return true
	}
	writeDecodeError(w, err)
	return false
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
