package daemon

// Ports packages/env/daemon/src/search.rs

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Pi-in-Go/PiG/internal/jsstring"
)

const (
	// searchTier sits above any score of one nucleo atom (a uint16): each tier of
	// name matches outranks the tiers below it.
	searchTier uint32 = 1 << 16
	// searchExact is the base of the top tier, entries named as the query or
	// starting with it (searchTopScore): above every other tier, also less the
	// most a depth takes off.
	searchExact uint32 = 3 * searchTier
	// searchGoodNameNum / searchGoodNameDen is the share of a query matched
	// against itself that a file's name must score to count as a good name match.
	searchGoodNameNum uint32 = 3
	searchGoodNameDen uint32 = 4
	// searchGoodFolderNameNum / searchGoodFolderNameDen is the stricter share for
	// folders.
	searchGoodFolderNameNum uint32 = 9
	searchGoodFolderNameDen uint32 = 10
	// searchNameMatch is what a file name matching less well adds: one matched
	// character's worth (nucleo's SCORE_MATCH), so it wins ties with the same
	// match in a folder's name.
	searchNameMatch uint32 = 16
	// searchOut marks progress of an entry outside the scope.
	searchOut uint8 = ^uint8(0)
)

// searchScope returns the directory a query names before its last `/`, segment
// by segment (each exactly, else in any ASCII case), and the rest of the query
// below it. Segments not found yet stay in the rest (searchRoot and the whole
// query when none is found).
func searchScope(c *searchCorpus, text string) (uint32, string) {
	slash := strings.LastIndexByte(text, '/')
	if slash < 0 {
		return searchRoot, text
	}
	at := searchRoot
	rest := text
	prefix := text[:slash]
	for {
		segment, after, more := strings.Cut(prefix, "/")
		if len(segment) == 0 {
			break
		}
		exact := searchRoot
		folded := searchRoot
		for i := range c.entries {
			entry := &c.entries[i]
			if entry.parent != at || !entry.dir {
				continue
			}
			idx := uint32(i)
			name := c.name(idx)
			if name == segment {
				exact = idx
				break
			}
			if folded == searchRoot && searchEqualASCIIFold(name, segment) {
				folded = idx
			}
		}
		found := exact
		if found == searchRoot {
			found = folded
		}
		if found == searchRoot {
			break
		}
		at = found
		rest = strings.TrimLeft(rest[len(segment):], "/")
		if !more {
			break
		}
		prefix = after
	}
	return at, rest
}

// searchMatches returns up to limit matches below scope for rest (both empty
// directory listings and ranked fuzzy queries), each formatted as an Object
// with path, dir, and optional marks (UTF-16 highlight offsets).
func searchMatches(c *searchCorpus, scope uint32, rest string, limit int) []Object {
	var found []searchHit
	pattern := parseSearchPattern(rest)
	if rest == "" {
		found = searchChildren(c, scope, limit)
	} else {
		found = searchRank(c, scope, rest, pattern, limit)
	}
	below := 0
	if scope != searchRoot {
		below = len(c.path(scope)) + 1
	}

	matches := make([]Object, 0, len(found))
	for _, hit := range found {
		entry := &c.entries[hit.index]
		path := c.path(hit.index)
		marks := searchMarks(path, below, pattern, hit.byName)
		item := Object{
			"path": path,
			"dir":  entry.dir,
		}
		if len(marks) > 0 {
			item["marks"] = marks
		}
		matches = append(matches, item)
	}
	return matches
}

type searchHit struct {
	index  uint32
	byName bool
}

// searchMarks returns the UTF-16 offsets into path of the characters the query
// matched, for highlighting: the folder it named (scope, with its `/`), then
// the rest's match, in the entry's name when its name ranked it (byName), else
// in its path below the folder.
func searchMarks(path string, below int, pattern *searchPattern, byName bool) []uint32 {
	start := below
	if byName && len(pattern.atoms) == 1 {
		start = strings.LastIndexByte(path, '/') + 1
	}
	indices := pattern.indices(path[start:])
	if below == 0 && len(indices) == 0 {
		return nil
	}
	marks := make([]uint32, 0, below+len(indices))
	var offset uint32
	pos := 0
	for at, r := range path {
		if at < below {
			marks = append(marks, offset)
		} else if at >= start {
			if len(indices) == 0 {
				break
			}
			if pos == indices[0] {
				marks = append(marks, offset)
				indices = indices[1:]
			}
			pos++
		}
		offset++
		if r > 0xffff {
			offset++
		}
	}
	return marks
}

type searchChildKey struct {
	index  uint32
	notDir bool
	hidden bool
	lower  string
}

// searchChildren returns the entries of directory scope: directories first,
// hidden names last, then by lower-case name.
func searchChildren(c *searchCorpus, scope uint32, limit int) []searchHit {
	var items []searchChildKey
	for i := range c.entries {
		entry := &c.entries[i]
		if entry.parent != scope {
			continue
		}
		idx := uint32(i)
		name := c.name(idx)
		items = append(items, searchChildKey{
			index:  idx,
			notDir: !entry.dir,
			hidden: len(name) > 0 && name[0] == '.',
			lower:  jsstring.ToLower(name),
		})
	}
	slices.SortFunc(items, func(a, b searchChildKey) int {
		if a.notDir != b.notDir {
			if a.notDir {
				return 1
			}
			return -1
		}
		if a.hidden != b.hidden {
			if a.hidden {
				return 1
			}
			return -1
		}
		if a.lower != b.lower {
			return strings.Compare(a.lower, b.lower)
		}
		return cmp.Compare(a.index, b.index)
	})
	out := make([]searchHit, min(len(items), limit))
	for i := range out {
		out[i].index = items[i].index
	}
	return out
}

// searchRanked is a ranked candidate; the smallest (per searchCompareRanked) is
// the best: the highest score, then the cheapest, then by name and walk order.
type searchRanked struct {
	score uint32
	cost  uint8
	name  string
	index uint32
}

// searchCompareRanked returns < 0 when a is better than b, > 0 when a is worse
// than b, and 0 when equal.
func searchCompareRanked(a, b searchRanked) int {
	if a.score != b.score {
		return cmp.Compare(b.score, a.score)
	}
	if a.cost != b.cost {
		return cmp.Compare(a.cost, b.cost)
	}
	if a.name != b.name {
		return strings.Compare(a.name, b.name)
	}
	return cmp.Compare(a.index, b.index)
}

// searchBest holds the best limit candidates (in a max-heap ordered so top[0]
// is the worst kept candidate) and the cheapest folder named as the query.
type searchBest struct {
	top       []searchRanked
	folder    searchRanked
	hasFolder bool
	limit     int
}

func (b *searchBest) offer(candidate searchRanked) {
	if len(b.top) < b.limit {
		b.top = append(b.top, candidate)
		b.siftUp(len(b.top) - 1)
	} else if searchCompareRanked(candidate, b.top[0]) < 0 {
		b.top[0] = candidate
		b.siftDown(0)
	}
}

// offerFolder records a top-tier folder (searchTopScore), keeping the best one
// (the shallowest).
func (b *searchBest) offerFolder(candidate searchRanked) {
	if !b.hasFolder || searchCompareRanked(candidate, b.folder) < 0 {
		b.folder = candidate
		b.hasFolder = true
	}
}

func (b *searchBest) siftUp(i int) {
	for i > 0 {
		parent := (i - 1) / 2 //portlint:allow numbers a zero-based heap parent is an integer index
		// Keep the worst candidate at the root (max-heap by searchCompareRanked).
		if searchCompareRanked(b.top[i], b.top[parent]) <= 0 {
			break
		}
		b.top[i], b.top[parent] = b.top[parent], b.top[i]
		i = parent
	}
}

func (b *searchBest) siftDown(i int) {
	n := len(b.top)
	for {
		left := 2*i + 1
		if left >= n {
			break
		}
		worst := left
		if right := left + 1; right < n && searchCompareRanked(b.top[right], b.top[left]) > 0 {
			worst = right
		}
		if searchCompareRanked(b.top[worst], b.top[i]) <= 0 {
			break
		}
		b.top[i], b.top[worst] = b.top[worst], b.top[i]
		i = worst
	}
}

// intoSorted returns the best candidates first, each with whether its own name
// ranked it (a tier above the path's score).
func (b *searchBest) intoSorted() []searchHit {
	if b.hasFolder {
		kept := b.top[:0]
		for _, candidate := range b.top {
			if candidate.index != b.folder.index {
				kept = append(kept, candidate)
			}
		}
		b.top = kept
		for i := len(b.top)/2 - 1; i >= 0; i-- { //portlint:allow numbers start at the last non-leaf heap index
			b.siftDown(i)
		}
		b.offer(b.folder)
	}
	slices.SortFunc(b.top, searchCompareRanked)
	out := make([]searchHit, len(b.top))
	for i, candidate := range b.top {
		out[i] = searchHit{
			index:  candidate.index,
			byName: candidate.score >= searchTier,
		}
	}
	return out
}

// searchQuery is a query prepared for ranking.
type searchQuery struct {
	path    []byte
	pattern *searchPattern
	// name is set for one plain fuzzy word without `/`; a query with a `/` is
	// about paths.
	name       *searchNameQuery
	plainASCII bool
}

// searchNameQuery is the single word entry names are matched against.
type searchNameQuery struct {
	pattern    *searchPattern
	folded     string
	length     int
	good       uint32
	goodFolder uint32
}

type searchNamedKind uint8

const (
	searchNamedNo searchNamedKind = iota
	searchNamedExact
	searchNamedStarts
	searchNamedGood
	searchNamedWeak
)

func newSearchQuery(pattern *searchPattern, text string) searchQuery {
	var name *searchNameQuery
	if len(pattern.atoms) == 1 && pattern.atoms[0].plain && !strings.ContainsRune(text, '/') {
		needle := pattern.atoms[0].needle
		perfect, ok := pattern.score(needle)
		if !ok {
			perfect = 0
		}
		name = &searchNameQuery{
			pattern:    pattern,
			folded:     jsstring.ToLower(needle),
			length:     utf8.RuneCountInString(needle),
			good:       searchThreshold(perfect, searchGoodNameNum, searchGoodNameDen),
			goodFolder: searchThreshold(perfect, searchGoodFolderNameNum, searchGoodFolderNameDen),
		}
	}

	plain := len(pattern.atoms) > 0
	for i := range pattern.atoms {
		a := &pattern.atoms[i]
		if !a.plain || !a.ascii || len(a.needle) >= int(searchOut) { //portlint:allow utf16units search.rs:879 reserves OUT only for an ASCII byte sequence
			plain = false
			break
		}
	}
	return searchQuery{pattern: pattern, name: name, plainASCII: plain}
}

func searchThreshold(perfect, numerator, denominator uint32) uint32 {
	return uint32(uint64(perfect) * uint64(numerator) / uint64(denominator)) //portlint:allow numbers search.rs:864-865 uses unsigned integer thresholds
}

func (n *searchNameQuery) of(name string, dir bool) (searchNamedKind, uint32) {
	score, ok := n.pattern.score(name)
	if !ok {
		return searchNamedNo, 0
	}
	if utf8.RuneCountInString(name) == n.length {
		return searchNamedExact, 0
	}
	stem := searchStem(name)
	if len(stem) != len(name) && utf8.RuneCountInString(stem) == n.length {
		if _, ok := n.pattern.score(stem); ok {
			return searchNamedExact, 0
		}
	}
	if searchStartsFolded(name, n.folded) {
		return searchNamedStarts, 0
	}
	threshold := n.good
	if dir {
		threshold = n.goodFolder
	}
	if score >= threshold {
		return searchNamedGood, score
	}
	return searchNamedWeak, score
}

// searchTopScore returns the score of a top-tier entry at cost: the shallower
// first, then a name that is the word (exact) before one that starts with it.
func searchTopScore(cost uint8, exact bool) uint32 {
	score := searchExact - 2*uint32(cost)
	if exact {
		score++
	}
	return score
}

// searchRank returns the best limit entries below scope for text, best first,
// each with whether its own name ranked it.
func searchRank(c *searchCorpus, scope uint32, text string, pattern *searchPattern, limit int) []searchHit {
	if limit <= 0 || len(c.entries) == 0 {
		return nil
	}
	query := newSearchQuery(pattern, text)
	best := searchBest{limit: limit}

	if !query.plainASCII {
		for i := range c.entries {
			entry := &c.entries[i]
			if scope != searchRoot && !c.below(entry.parent, scope) {
				continue
			}
			searchScoreCandidate(c, scope, uint32(i), false, &query, &best)
		}
		return best.intoSorted()
	}

	// Each pass advances one word through the tree in parent-first order. Retain only the intersection across words, not a matrix of entries × terms.
	progress := make([]uint8, len(c.entries))
	var rejected []bool
	if len(pattern.atoms) > 1 {
		rejected = make([]bool, len(c.entries))
	}
	for w := range pattern.atoms {
		word := pattern.atoms[w].needle
		last := w == len(pattern.atoms)-1
		anyMatch := false
		for i := range c.entries {
			parent := c.entries[i].parent
			var done uint8
			inherited := false
			if parent != scope {
				if parent == searchRoot || progress[parent] == searchOut {
					progress[i] = searchOut
					continue
				}
				done = progress[parent]
				inherited = int(done) == len(word) && (rejected == nil || !rejected[parent])
				done = searchAdvance(done, "/", word)
			}
			progress[i] = searchAdvance(done, c.name(uint32(i)), word)
			if int(progress[i]) != len(word) || (rejected != nil && rejected[i]) {
				if !last {
					rejected[i] = true
				}
				continue
			}
			anyMatch = true
			if last {
				searchScoreCandidate(c, scope, uint32(i), inherited, &query, &best)
			}
		}
		if !anyMatch {
			break
		}
	}
	return best.intoSorted()
}

func searchScoreCandidate(c *searchCorpus, scope uint32, index uint32, inherited bool, query *searchQuery, best *searchBest) {
	entry := &c.entries[index]
	name := c.name(index)
	candidate := searchRanked{
		score: 0,
		cost:  entry.cost,
		name:  name,
		index: index,
	}
	if !inherited {
		path := name
		if entry.parent != scope {
			query.path = c.appendPath(query.path[:0], index, scope)
			path = string(query.path)
		}
		score, ok := query.pattern.score(path)
		if !ok {
			return
		}
		candidate.score = score
	}
	kind := searchNamedNo
	var nameScore uint32
	if query.name != nil {
		kind, nameScore = query.name.of(name, entry.dir)
	}
	switch kind {
	case searchNamedExact, searchNamedStarts:
		if entry.dir {
			// One folder of the word's name rises (the cheapest): more of them would
			// push out the files named so. The others keep their path's score.
			folder := candidate
			folder.score = searchTopScore(entry.cost, kind == searchNamedExact)
			best.offerFolder(folder)
		} else {
			candidate.score = searchTopScore(entry.cost, kind == searchNamedExact)
		}
	case searchNamedGood:
		candidate.score = searchTier + nameScore
	case searchNamedWeak:
		if !entry.dir && !inherited {
			if lifted := nameScore + searchNameMatch; lifted > candidate.score {
				candidate.score = lifted
			}
		}
	}
	if !inherited || candidate.score >= searchTier {
		best.offer(candidate)
	}
}

// searchAdvance advances done characters of the lower-case ASCII word matched
// in order over text in any ASCII case.
func searchAdvance(done uint8, text, word string) uint8 {
	pos := int(done)
	for i := range len(text) {
		if pos == len(word) { //portlint:allow utf16units search.rs:1042 counts bytes in an ASCII query word
			break
		}
		if asciiLower(text[i]) == word[pos] { //portlint:allow utf16units search.rs:1045 advances by ASCII bytes only
			pos++
		}
	}
	return uint8(pos)
}

// searchStem returns name before its extension (`README.md` -> `README`); a
// leading dot starts no extension.
func searchStem(name string) string {
	for i, r := range name {
		if i != 0 && r == '.' {
			return name[:i] //portlint:allow utf16units range supplies the rune boundary of the first non-leading dot (search.rs:1055)
		}
	}
	return name
}

// searchStartsFolded reports whether name starts with folded (lower case) in
// any case.
func searchStartsFolded(name, folded string) bool {
	if len(folded) == 0 {
		return true
	}
	fi := 0
	for _, nr := range name {
		if nr == 'İ' {
			if !strings.HasPrefix(folded[fi:], "i") {
				return false
			}
			fi++
			if fi == len(folded) {
				return true
			}
			nr = '\u0307'
		}
		lr := unicode.ToLower(nr)
		fr, size := utf8.DecodeRuneInString(folded[fi:])
		if lr != fr {
			return false
		}
		fi += size
		if fi == len(folded) {
			return true
		}
	}
	return false
}

func searchEqualASCIIFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range len(a) {
		if asciiLower(a[i]) != asciiLower(b[i]) {
			return false
		}
	}
	return true
}
