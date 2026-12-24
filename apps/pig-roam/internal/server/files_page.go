// SPDX-License-Identifier: MIT
package server

import (
	"bytes"
	"io"
	"net/http"
	"unicode/utf8"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/files"
	"golang.org/x/net/html"
)

// A page is a reading view, never a same-origin HTML response. Only structural
// elements and text cross the API; no attributes, URLs or active content do.
type pagePart struct {
	Tag      string     `json:"tag,omitempty"`
	Text     string     `json:"text,omitempty"`
	Children []pagePart `json:"children,omitempty"`
}

func (s *Server) handleFilesPage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	root, entry, ok := s.statWorkspaceEntry(w, r)
	if !ok {
		return
	}
	defer root.Close()
	if entry.Kind != files.KindFile || !files.IsPage(entry.Name) {
		writeJSONError(w, http.StatusUnsupportedMediaType, "not an HTML page")
		return
	}
	if entry.Size > files.FilesTextMax {
		writeJSONError(w, http.StatusRequestEntityTooLarge, "page exceeds maximum preview size")
		return
	}
	f, err := root.Open(entry.Path)
	if err != nil {
		writeJSONError(w, http.StatusForbidden, "file is not accessible")
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, files.FilesTextMax+1))
	if err != nil || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		writeJSONError(w, http.StatusUnsupportedMediaType, "not a UTF-8 page")
		return
	}
	if int64(len(data)) > files.FilesTextMax {
		writeJSONError(w, http.StatusRequestEntityTooLarge, "page exceeds maximum preview size")
		return
	}
	doc, err := html.Parse(bytes.NewReader(data))
	if err != nil {
		writeJSONError(w, http.StatusUnprocessableEntity, "cannot parse page")
		return
	}
	page := pagePart{}
	remaining := 8192
	if !appendPageParts(&page, doc, 0, &remaining) {
		writeJSONError(w, http.StatusRequestEntityTooLarge, "page exceeds maximum preview complexity")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, page)
}

func appendPageParts(parent *pagePart, node *html.Node, depth int, remaining *int) bool {
	if depth > 64 || *remaining == 0 {
		return false
	}
	*remaining--
	if node.Type == html.TextNode {
		parent.Children = append(parent.Children, pagePart{Text: node.Data})
		return true
	}
	if node.Type == html.ElementNode {
		if node.Namespace != "" {
			return true
		}
		for _, attr := range node.Attr {
			if attr.Key == "hidden" {
				return true
			}
		}
		switch node.Data {
		case "head", "script", "style", "iframe", "object", "template", "noscript", "textarea", "select":
			return true
		case "h1", "h2", "h3", "h4", "h5", "h6", "p", "div", "br", "hr", "blockquote", "pre", "code",
			"strong", "em", "b", "i", "s", "sup", "sub", "ol", "ul", "li", "dl", "dt", "dd",
			"table", "caption", "thead", "tbody", "tfoot", "tr", "td", "th":
			parent.Children = append(parent.Children, pagePart{Tag: node.Data})
			parent = &parent.Children[len(parent.Children)-1]
		}
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if !appendPageParts(parent, child, depth+1, remaining) {
			return false
		}
	}
	return true
}
