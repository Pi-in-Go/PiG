// SPDX-License-Identifier: MIT

package daemon

// Ports packages/env/daemon/src/search.rs.

import (
	"slices"
	"strings"
)

const searchRoot uint32 = ^uint32(0)

// The walk appends parents before children. Only matching candidates need a full path.
type searchCorpus struct {
	names     strings.Builder
	entries   []searchEntry
	truncated bool
}

type searchEntry struct {
	parent uint32
	name   uint32
	length uint16
	cost   uint8
	dir    bool
}

func (c *searchCorpus) name(index uint32) string {
	e := c.entries[index]
	return c.names.String()[int(e.name) : int(e.name)+int(e.length)]
}

func (c *searchCorpus) path(index uint32) string {
	if index == searchRoot {
		return ""
	}
	if c.entries[index].parent == searchRoot {
		return c.name(index)
	}
	return string(c.appendPath(nil, index, searchRoot))
}

func (c *searchCorpus) appendPath(buf []byte, index, from uint32) []byte {
	var stack [32]uint32
	chain := stack[:0]
	size := 0
	for i := index; i != from && i != searchRoot; i = c.entries[i].parent {
		chain = append(chain, i)
		size += int(c.entries[i].length)
	}
	if cap(buf) < size+len(chain)-1 {
		buf = make([]byte, 0, size+len(chain)-1)
	}
	for i, entry := range slices.Backward(chain) {
		buf = append(buf, c.name(entry)...)
		if i != 0 {
			buf = append(buf, '/')
		}
	}
	return buf
}

func (c *searchCorpus) below(index, dir uint32) bool {
	for index != searchRoot && index != dir {
		index = c.entries[index].parent
	}
	return index == dir
}

func (s *fileSearch) query(request Object) (Object, *Failure) {
	text, failure := field(request, "query")
	if failure != nil {
		return nil, failure
	}
	limit := 20
	if value := request["limit"]; value != nil {
		n, ok := unsignedNumber(value)
		if !ok {
			return nil, newFailure("EINVAL", "invalid field limit")
		}
		limit = int(min(max(n, 1), 200))
	}
	// A query that names a deferred directory can restart the walk. Sample completeness after focusing, while the matching corpus is still pinned.
	s.mu.RLock()
	defer s.mu.RUnlock()
	c := &s.corpus
	scope, rest := searchScope(c, strings.TrimPrefix(text, "./"))
	s.focus(scope)
	complete := s.complete()
	return Object{
		"matches":   searchMatches(c, scope, rest, limit),
		"scanned":   len(c.entries),
		"complete":  complete,
		"truncated": c.truncated,
	}, nil
}
