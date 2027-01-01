package daemon

import (
	"math"
	"slices"
	"unicode"
	"unicode/utf8"
)

const (
	scoreMatch               uint16 = 16
	penaltyGapStart          uint16 = 3
	penaltyGapExtension      uint16 = 1
	bonusBoundary            uint16 = scoreMatch / 2
	bonusBoundaryWhite       uint16 = bonusBoundary
	bonusBoundaryDelimiter   uint16 = bonusBoundary + 1
	bonusCamel123            uint16 = bonusBoundary - penaltyGapStart
	bonusNonWord             uint16 = bonusBoundary
	bonusConsecutive         uint16 = penaltyGapStart + penaltyGapExtension
	bonusFirstCharMultiplier uint16 = 2

	// Matrix bounds matching nucleo-matcher's fixed slab so DP stays bounded and falls back to greedy.
	maxMatrixSize      = 100 * 1024
	maxNeedleLen       = 2048
	maxScratchDataSize = 2048*(4+1+2+8) + maxMatrixSize
	maxRetainedRunes   = 4096
)

type scoreCell struct {
	score            uint16
	consecutiveBonus uint8
	matched          bool
}

var unmatchedCell = scoreCell{
	score:            0,
	consecutiveBonus: 0,
	matched:          true,
}

type scoreScratch struct {
	haystackRunes []rune
	needleRunes   []rune
	normASCII     []byte
	normRunes     []rune
	bonus         []uint8
	rowOffs       []uint16
	currentRow    []scoreCell
	matrix        []uint8
}

func (s *scoreScratch) decodeHaystack(text string, marks bool) []rune {
	buf := s.haystackRunes[:0]
	if marks {
		for _, r := range text {
			buf = append(buf, r)
		}
	} else {
		buf = searchGraphemes(buf, text)
	}
	if cap(buf) <= maxRetainedRunes {
		s.haystackRunes = buf
	}
	return buf
}

func (s *scoreScratch) asciiNeedleRunes(needle string) []rune {
	buf := s.needleRunes[:0]
	for i := range len(needle) {
		buf = append(buf, rune(needle[i]))
	}
	if cap(buf) <= maxRetainedRunes {
		s.needleRunes = buf
	}
	return buf
}

func (s *scoreScratch) canAllocMatrix(hLen, nLen, charBytes int) bool {
	if hLen < nLen || hLen > math.MaxUint16 || nLen > maxNeedleLen {
		return false
	}
	cells := hLen * nLen
	if cells > maxMatrixSize {
		return false
	}
	width := hLen + 1 - nLen
	total := hLen*charBytes + hLen + nLen*2 + width*8 + width*nLen
	return total <= maxScratchDataSize
}

func (s *scoreScratch) workspace(hLen, nLen int, needMatrix bool) ([]uint8, []uint16, []scoreCell, []uint8) {
	if cap(s.bonus) < hLen {
		s.bonus = make([]uint8, hLen)
	}
	if cap(s.rowOffs) < nLen {
		s.rowOffs = make([]uint16, nLen)
	}
	width := hLen + 1 - nLen
	if cap(s.currentRow) < width {
		s.currentRow = make([]scoreCell, width)
	}
	var matrix []uint8
	if needMatrix {
		need := width * nLen
		if cap(s.matrix) < need {
			s.matrix = make([]uint8, need)
		}
		matrix = s.matrix[:need]
	}
	return s.bonus[:hLen], s.rowOffs[:nLen], s.currentRow[:width], matrix
}

func bonusFor(prevClass, class charClass) uint16 {
	if class > charClassDelimiter {
		switch prevClass {
		case charClassWhitespace:
			return bonusBoundaryWhite
		case charClassDelimiter:
			return bonusBoundaryDelimiter
		case charClassNonWord:
			return bonusBoundary
		}
	}
	if (prevClass == charClassLower && class == charClassUpper) ||
		(prevClass != charClassNumber && class == charClassNumber) {
		return bonusCamel123
	}
	if class == charClassWhitespace {
		return bonusBoundaryWhite
	}
	if class == charClassNonWord {
		return bonusNonWord
	}
	return 0
}

func subtractPenalty(a, b uint16) uint16 {
	if a <= b {
		return 0
	}
	return a - b
}

func packMatrixCell(pMatch, mMatch bool) uint8 {
	var b uint8
	if pMatch {
		b |= 1
	}
	if mMatch {
		b |= 2
	}
	return b
}

func getMatrixCell(cell uint8, mMatrix bool) bool {
	if mMatrix {
		return cell&2 != 0
	}
	return cell&1 != 0
}

func nextMCell(pScore, bonus uint16, mCell scoreCell) scoreCell {
	if mCell == unmatchedCell {
		return scoreCell{
			score:            pScore + bonus + scoreMatch,
			consecutiveBonus: uint8(bonus),
			matched:          false,
		}
	}
	cb := max(uint16(mCell.consecutiveBonus), bonusConsecutive)
	if bonus >= bonusBoundary && bonus > cb {
		cb = bonus
	}
	scoreMatchPath := mCell.score + max(cb, bonus)
	scoreSkipPath := pScore + bonus
	if scoreMatchPath > scoreSkipPath {
		return scoreCell{
			score:            scoreMatchPath + scoreMatch,
			consecutiveBonus: uint8(cb),
			matched:          true,
		}
	}
	return scoreCell{
		score:            scoreSkipPath + scoreMatch,
		consecutiveBonus: uint8(bonus),
		matched:          false,
	}
}

func pScore(prevP, prevM uint16) (uint16, bool) {
	scoreMatchPath := subtractPenalty(prevM, penaltyGapStart)
	scoreSkipPath := subtractPenalty(prevP, penaltyGapExtension)
	if scoreMatchPath > scoreSkipPath {
		return scoreMatchPath, true
	}
	return scoreSkipPath, false
}

func (p *searchPattern) scoreAtom(atom *searchAtom, text string, out *[]int) (uint16, bool) {
	rec := out
	if atom.negative {
		rec = nil
	}
	var score uint16
	var ok bool
	// search.rs uses Utf32Str::Unicode for marks even on ASCII paths. Its substring boundary differs from the ranking path.
	if out == nil && isASCII(text) {
		if !atom.ascii {
			ok = false
		} else {
			score, ok = p.matchASCII(atom, text, rec)
		}
	} else {
		haystack := p.scratch.decodeHaystack(text, out != nil)
		if out == nil && len(text) != len(haystack) && slices.IndexFunc(haystack, func(r rune) bool { return r >= utf8.RuneSelf }) < 0 {
			// Utf32Str::new keeps the original byte string when every grapheme head is ASCII.
			if atom.ascii {
				score, ok = p.matchASCII(atom, text, rec)
			}
			if atom.negative {
				return 0, !ok
			}
			return score, ok
		}
		needle := atom.runes
		if atom.ascii {
			needle = p.scratch.asciiNeedleRunes(atom.needle)
		}
		score, ok = p.matchRunes(atom, haystack, needle, rec)
	}
	if atom.negative {
		if ok {
			return 0, false
		}
		return 0, true
	}
	return score, ok
}

func (p *searchPattern) matchASCII(atom *searchAtom, haystack string, out *[]int) (uint16, bool) {
	needle := atom.needle
	if len(needle) == 0 {
		return 0, true
	}
	switch atom.kind {
	case atomExact:
		return exactMatchASCII(haystack, needle, out)
	case atomPrefix:
		return prefixMatchASCII(haystack, needle, out)
	case atomPostfix:
		return postfixMatchASCII(haystack, needle, out)
	case atomSubstring:
		return substringMatchASCII(haystack, needle, out)
	default:
		return p.fuzzyMatchASCII(haystack, needle, out)
	}
}

func (p *searchPattern) matchRunes(atom *searchAtom, haystack, needle []rune, out *[]int) (uint16, bool) {
	if len(needle) == 0 {
		return 0, true
	}
	switch atom.kind {
	case atomExact:
		return exactMatchRunes(haystack, needle, atom.normalize, out)
	case atomPrefix:
		return prefixMatchRunes(haystack, needle, atom.normalize, out)
	case atomPostfix:
		return postfixMatchRunes(haystack, needle, atom.normalize, out)
	case atomSubstring:
		return substringMatchRunes(haystack, needle, atom.normalize, out)
	default:
		return p.fuzzyMatchRunes(haystack, needle, atom.normalize, out)
	}
}

func leadingWhitespaceASCII(s string) int {
	for i := range len(s) {
		if !isASCIIWhitespace(s[i]) {
			return i
		}
	}
	return 0
}

func trailingWhitespaceASCII(s string) int {
	for i := len(s) - 1; i >= 0; i-- {
		if !isASCIIWhitespace(s[i]) {
			return len(s) - 1 - i
		}
	}
	return 0
}

func leadingWhitespaceRunes(s []rune) int {
	for i, r := range s {
		if !unicode.IsSpace(r) {
			return i
		}
	}
	return 0
}

func trailingWhitespaceRunes(s []rune) int {
	for i, r := range slices.Backward(s) {
		if !unicode.IsSpace(r) {
			return len(s) - 1 - i
		}
	}
	return 0
}

func exactSpanASCII(haystack, needle string, start, end int, out *[]int) (uint16, bool) {
	if len(needle) != end-start {
		return 0, false
	}
	for i := range len(needle) {
		if asciiLower(haystack[start+i]) != needle[i] {
			return 0, false
		}
	}
	return calculateScoreASCII(haystack, needle, start, end, out), true
}

func exactMatchASCII(haystack, needle string, out *[]int) (uint16, bool) {
	leading := 0
	trailing := 0
	if !isASCIIWhitespace(needle[0]) {
		leading = leadingWhitespaceASCII(haystack)
	}
	if !isASCIIWhitespace(needle[len(needle)-1]) {
		trailing = trailingWhitespaceASCII(haystack)
	}
	if trailing == len(haystack) || leading > len(haystack)-trailing {
		return 0, false
	}
	return exactSpanASCII(haystack, needle, leading, len(haystack)-trailing, out)
}

func prefixMatchASCII(haystack, needle string, out *[]int) (uint16, bool) {
	leading := 0
	if !isASCIIWhitespace(needle[0]) {
		leading = leadingWhitespaceASCII(haystack)
	}
	if len(haystack)-leading < len(needle) {
		return 0, false
	}
	return exactSpanASCII(haystack, needle, leading, leading+len(needle), out)
}

func postfixMatchASCII(haystack, needle string, out *[]int) (uint16, bool) {
	trailing := 0
	if !isASCIIWhitespace(needle[len(needle)-1]) {
		trailing = trailingWhitespaceASCII(haystack)
	}
	if len(haystack)-trailing < len(needle) {
		return 0, false
	}
	end := len(haystack) - trailing
	return exactSpanASCII(haystack, needle, end-len(needle), end, out)
}

func substringMatch1ASCII(haystack string, target byte, out *[]int) (uint16, bool) {
	var maxScore uint16
	maxPos := 0
	for i := range len(haystack) {
		if asciiLower(haystack[i]) != target {
			continue
		}
		prevClass := charClassDelimiter
		if i > 0 {
			prevClass = charClassASCII(haystack[i-1])
		}
		bonus := bonusFor(prevClass, charClassASCII(haystack[i]))
		score := bonus*bonusFirstCharMultiplier + scoreMatch
		if score > maxScore {
			maxScore = score
			maxPos = i
			if bonus >= bonusBoundaryWhite {
				break
			}
		}
	}
	if maxScore == 0 {
		return 0, false
	}
	if out != nil {
		*out = append(*out, maxPos)
	}
	return maxScore, true
}

func substringMatchASCII(haystack, needle string, out *[]int) (uint16, bool) {
	if len(needle) > len(haystack) {
		return 0, false
	}
	if len(needle) == len(haystack) {
		return exactSpanASCII(haystack, needle, 0, len(haystack), out)
	}
	if len(needle) == 1 {
		return substringMatch1ASCII(haystack, needle[0], out)
	}
	var maxScore uint16
	maxPos := 0
	limit := len(haystack) - len(needle)
	first := needle[0]
	for i := 0; i <= limit; i++ {
		if asciiLower(haystack[i]) != first {
			continue
		}
		prevClass := charClassDelimiter
		if i > 0 {
			prevClass = charClassASCII(haystack[i-1])
		}
		bonus := bonusFor(prevClass, charClassASCII(haystack[i]))
		score := bonus*bonusFirstCharMultiplier + scoreMatch
		if score <= maxScore {
			continue
		}
		matched := true
		for j := 1; j < len(needle); j++ {
			if asciiLower(haystack[i+j]) != needle[j] {
				matched = false
				break
			}
		}
		if matched {
			maxScore = score
			maxPos = i
			if bonus >= bonusBoundaryWhite {
				break
			}
		}
	}
	if maxScore == 0 {
		return 0, false
	}
	return calculateScoreASCII(haystack, needle, maxPos, maxPos+len(needle), out), true
}

func prefilterASCII(haystack, needle string) (start, greedyEnd, end int, ok bool) {
	first := needle[0]
	limit := len(haystack) - len(needle) + 1
	start = -1
	for i := range limit {
		if asciiLower(haystack[i]) == first {
			start = i
			break
		}
	}
	if start < 0 {
		return 0, 0, 0, false
	}
	pos := start + 1
	for ni := 1; ni < len(needle); ni++ {
		target := needle[ni]
		found := -1
		for i := pos; i < len(haystack); i++ {
			if asciiLower(haystack[i]) == target {
				found = i
				break
			}
		}
		if found < 0 {
			return 0, 0, 0, false
		}
		pos = found + 1
	}
	greedyEnd = pos
	last := needle[len(needle)-1]
	end = greedyEnd
	for i := len(haystack) - 1; i >= greedyEnd; i-- {
		if asciiLower(haystack[i]) == last {
			end = i + 1
			break
		}
	}
	return start, greedyEnd, end, true
}

func (p *searchPattern) fuzzyMatchASCII(haystack, needle string, out *[]int) (uint16, bool) {
	if len(needle) > len(haystack) {
		return 0, false
	}
	if len(needle) == len(haystack) {
		return exactSpanASCII(haystack, needle, 0, len(haystack), out)
	}
	if len(needle) == 1 {
		return substringMatch1ASCII(haystack, needle[0], out)
	}
	start, greedyEnd, end, ok := prefilterASCII(haystack, needle)
	if !ok {
		return 0, false
	}
	if len(needle) == end-start {
		return calculateScoreASCII(haystack, needle, start, greedyEnd, out), true
	}
	hLen := end - start
	nLen := len(needle)
	if !p.scratch.canAllocMatrix(hLen, nLen, 1) {
		return fuzzyMatchGreedyASCII(haystack, needle, start, greedyEnd, out), true
	}
	return p.fuzzyMatchOptimalASCII(haystack, needle, start, end, out), true
}

func fuzzyMatchGreedyASCII(haystack, needle string, start, end int, out *[]int) uint16 {
	ni := len(needle) - 1
	for i := end - 1; i >= start; i-- {
		if asciiLower(haystack[i]) == needle[ni] {
			if ni == 0 {
				start = i
				break
			}
			ni--
		}
	}
	return calculateScoreASCII(haystack, needle, start, end, out)
}

func (p *searchPattern) fuzzyMatchOptimalASCII(haystack, needle string, start, end int, out *[]int) uint16 {
	hLen := end - start
	nLen := len(needle)
	recordIndices := out != nil
	bonus, rowOffs, currentRow, matrix := p.scratch.workspace(hLen, nLen, recordIndices)
	if cap(p.scratch.normASCII) < hLen {
		p.scratch.normASCII = make([]byte, hLen)
	}
	normH := p.scratch.normASCII[:hLen]

	prevClass := charClassDelimiter
	if start > 0 {
		prevClass = charClassASCII(haystack[start-1])
	}
	rowIdx := 0
	for i := range hLen {
		c, class := charClassAndNormalizeASCII(haystack[start+i])
		normH[i] = c
		bonus[i] = uint8(bonusFor(prevClass, class))
		prevClass = class
		if rowIdx < nLen && c == needle[rowIdx] {
			rowOffs[rowIdx] = uint16(i)
			rowIdx++
		}
	}

	return optimalScore(normH, []byte(needle), bonus, rowOffs, currentRow, matrix, start, out)
}

// Columns are relative to the diagonal: currentRow[j] is the best match ending at column j+r of row r. Only the winning candidates need a traceback matrix.
func optimalScore[T byte | rune](haystack, needle []T, bonus []uint8, rowOffs []uint16, currentRow []scoreCell, matrix []uint8, start int, out *[]int) uint16 {
	width := len(currentRow)
	cursor := 0
	for r := range len(needle) - 1 {
		first := int(rowOffs[r]) - r
		next := int(rowOffs[r+1]) - r - 1
		var prevP, prevM uint16
		for j := first; j < width; j++ {
			col := j + r
			p, fromMatch := pScore(prevP, prevM)
			cell := currentRow[j]
			if r == 0 {
				cell = unmatchedCell
				if haystack[col] == needle[0] {
					cell = scoreCell{score: uint16(bonus[col])*bonusFirstCharMultiplier + scoreMatch, consecutiveBonus: bonus[col]}
				}
			}
			if j >= next {
				currentRow[j] = unmatchedCell
				if haystack[col+1] == needle[r+1] {
					currentRow[j] = nextMCell(p, uint16(bonus[col+1]), cell)
				}
			}
			if out != nil {
				matrix[cursor] = packMatrixCell(fromMatch, cell.matched)
				cursor++
			}
			prevP, prevM = p, cell.score
		}
	}
	last := int(rowOffs[len(needle)-1]) + 1 - len(needle)
	best := last
	for j := last + 1; j < width; j++ {
		if currentRow[j].score >= currentRow[best].score {
			best = j
		}
	}
	if out != nil {
		reconstructOptimalPath(rowOffs, currentRow, matrix[:cursor], width, best-last, start, out)
	}
	return currentRow[best].score
}

func calculateScoreASCII(haystack, needle string, start, end int, out *[]int) uint16 {
	prevClass := charClassDelimiter
	if start > 0 {
		prevClass = charClassASCII(haystack[start-1])
	}
	if out != nil {
		*out = append(*out, start)
	}
	class := charClassASCII(haystack[start])
	firstBonus := bonusFor(prevClass, class)
	score := scoreMatch + firstBonus*bonusFirstCharMultiplier
	prevClass = class

	inGap := false
	consecutive := 1
	needleIdx := 1
	for pos := start + 1; pos < end; pos++ {
		c, class := charClassAndNormalizeASCII(haystack[pos])
		if needleIdx < len(needle) && c == needle[needleIdx] {
			if out != nil {
				*out = append(*out, pos)
			}
			bonus := bonusFor(prevClass, class)
			if consecutive != 0 {
				if bonus >= bonusBoundary && bonus > firstBonus {
					firstBonus = bonus
				}
				bonus = max(max(bonus, firstBonus), bonusConsecutive)
			} else {
				firstBonus = bonus
			}
			score += scoreMatch + bonus
			inGap = false
			consecutive++
			needleIdx++
		} else {
			penalty := penaltyGapStart
			if inGap {
				penalty = penaltyGapExtension
			}
			score = subtractPenalty(score, penalty)
			inGap = true
			consecutive = 0
		}
		prevClass = class
	}
	return score
}

func exactSpanRunes(haystack, needle []rune, start, end int, normalize bool, out *[]int) (uint16, bool) {
	if len(needle) != end-start {
		return 0, false
	}
	for i := range needle {
		if normalizeAndFoldRune(haystack[start+i], normalize) != needle[i] {
			return 0, false
		}
	}
	return calculateScoreRunes(haystack, needle, start, end, normalize, out), true
}

func exactMatchRunes(haystack, needle []rune, normalize bool, out *[]int) (uint16, bool) {
	leading := 0
	trailing := 0
	if !unicode.IsSpace(needle[0]) {
		leading = leadingWhitespaceRunes(haystack)
	}
	if !unicode.IsSpace(needle[len(needle)-1]) {
		trailing = trailingWhitespaceRunes(haystack)
	}
	if trailing == len(haystack) || leading > len(haystack)-trailing {
		return 0, false
	}
	return exactSpanRunes(haystack, needle, leading, len(haystack)-trailing, normalize, out)
}

func prefixMatchRunes(haystack, needle []rune, normalize bool, out *[]int) (uint16, bool) {
	leading := 0
	if !unicode.IsSpace(needle[0]) {
		leading = leadingWhitespaceRunes(haystack)
	}
	if len(haystack)-leading < len(needle) {
		return 0, false
	}
	return exactSpanRunes(haystack, needle, leading, leading+len(needle), normalize, out)
}

func postfixMatchRunes(haystack, needle []rune, normalize bool, out *[]int) (uint16, bool) {
	trailing := 0
	if !unicode.IsSpace(needle[len(needle)-1]) {
		trailing = trailingWhitespaceRunes(haystack)
	}
	if len(haystack)-trailing < len(needle) {
		return 0, false
	}
	end := len(haystack) - trailing
	return exactSpanRunes(haystack, needle, end-len(needle), end, normalize, out)
}

func substringMatchRunes(haystack, needle []rune, normalize bool, out *[]int) (uint16, bool) {
	if len(needle) > len(haystack) {
		return 0, false
	}
	if len(needle) == len(haystack) {
		return exactSpanRunes(haystack, needle, 0, len(haystack), normalize, out)
	}
	// nucleo-matcher 0.3.1 exact.rs:185-269. Unicode substring scans stop before the last possible start for multi-character needles. The previous class advances only on a matching initial.
	end := len(haystack) - len(needle)
	if len(needle) == 1 {
		end = len(haystack)
	}
	start := 0
	for start < end && normalizeAndFoldRune(haystack[start], normalize) != needle[0] {
		start++
	}
	prev := charClassDelimiter
	if start > 0 {
		prev = charClassRune(haystack[start-1])
	}
	var best uint16
	pos := -1
	for i := start; i < end; i++ {
		c, class := charClassAndNormalizeRune(haystack[i], normalize)
		if c != needle[0] {
			continue
		}
		bonus := bonusFor(prev, class)
		prev = class
		score := bonus*bonusFirstCharMultiplier + scoreMatch
		if score <= best {
			continue
		}
		j := 1
		for j < len(needle) && normalizeAndFoldRune(haystack[i+j], normalize) == needle[j] {
			j++
		}
		if j == len(needle) {
			pos, best = i, score
			if bonus >= bonusBoundaryWhite {
				break
			}
		}
	}
	if pos < 0 {
		return 0, false
	}
	if len(needle) == 1 {
		if out != nil {
			*out = append(*out, pos)
		}
		return best, true
	}
	return calculateScoreRunes(haystack, needle, pos, pos+len(needle), normalize, out), true
}

func prefilterRunes(haystack, needle []rune, normalize bool) (start, greedyEnd, end int, ok bool) {
	first := needle[0]
	limit := len(haystack) - len(needle) + 1
	start = -1
	for i := range limit {
		if normalizeAndFoldRune(haystack[i], normalize) == first {
			start = i
			break
		}
	}
	if start < 0 {
		return 0, 0, 0, false
	}
	pos := start + 1
	for ni := 1; ni < len(needle); ni++ {
		target := needle[ni]
		found := -1
		for i := pos; i < len(haystack); i++ {
			if normalizeAndFoldRune(haystack[i], normalize) == target {
				found = i
				break
			}
		}
		if found < 0 {
			return 0, 0, 0, false
		}
		pos = found + 1
	}
	greedyEnd = pos
	last := needle[len(needle)-1]
	end = greedyEnd
	for i := len(haystack) - 1; i >= greedyEnd; i-- {
		if normalizeAndFoldRune(haystack[i], normalize) == last {
			end = i + 1
			break
		}
	}
	return start, greedyEnd, end, true
}

func (p *searchPattern) fuzzyMatchRunes(haystack, needle []rune, normalize bool, out *[]int) (uint16, bool) {
	if len(needle) > len(haystack) {
		return 0, false
	}
	if len(needle) == len(haystack) {
		return exactSpanRunes(haystack, needle, 0, len(haystack), normalize, out)
	}
	if len(needle) == 1 {
		return substringMatchRunes(haystack, needle, normalize, out)
	}
	start, greedyEnd, end, ok := prefilterRunes(haystack, needle, normalize)
	if !ok {
		return 0, false
	}
	if len(needle) == end-start {
		return calculateScoreRunes(haystack, needle, start, greedyEnd, normalize, out), true
	}
	hLen := end - start
	nLen := len(needle)
	if !p.scratch.canAllocMatrix(hLen, nLen, utf8.UTFMax) {
		return fuzzyMatchGreedyRunes(haystack, needle, start, greedyEnd, normalize, out), true
	}
	return p.fuzzyMatchOptimalRunes(haystack, needle, start, end, normalize, out), true
}

func fuzzyMatchGreedyRunes(haystack, needle []rune, start, end int, normalize bool, out *[]int) uint16 {
	ni := len(needle) - 1
	for i := end - 1; i >= start; i-- {
		if normalizeAndFoldRune(haystack[i], normalize) == needle[ni] {
			if ni == 0 {
				start = i
				break
			}
			ni--
		}
	}
	return calculateScoreRunes(haystack, needle, start, end, normalize, out)
}

func (p *searchPattern) fuzzyMatchOptimalRunes(haystack, needle []rune, start, end int, normalize bool, out *[]int) uint16 {
	hLen := end - start
	nLen := len(needle)
	recordIndices := out != nil
	bonus, rowOffs, currentRow, matrix := p.scratch.workspace(hLen, nLen, recordIndices)
	if cap(p.scratch.normRunes) < hLen {
		p.scratch.normRunes = make([]rune, hLen)
	}
	normH := p.scratch.normRunes[:hLen]

	prevClass := charClassDelimiter
	if start > 0 {
		prevClass = charClassRune(haystack[start-1])
	}
	rowIdx := 0
	for i := range hLen {
		c, class := charClassAndNormalizeRune(haystack[start+i], normalize)
		normH[i] = c
		bonus[i] = uint8(bonusFor(prevClass, class))
		prevClass = class
		if rowIdx < nLen && c == needle[rowIdx] {
			rowOffs[rowIdx] = uint16(i)
			rowIdx++
		}
	}

	return optimalScore(normH, needle, bonus, rowOffs, currentRow, matrix, start, out)
}

func calculateScoreRunes(haystack, needle []rune, start, end int, normalize bool, out *[]int) uint16 {
	prevClass := charClassDelimiter
	if start > 0 {
		prevClass = charClassRune(haystack[start-1])
	}
	if out != nil {
		*out = append(*out, start)
	}
	class := charClassRune(haystack[start])
	firstBonus := bonusFor(prevClass, class)
	score := scoreMatch + firstBonus*bonusFirstCharMultiplier
	prevClass = class

	inGap := false
	consecutive := 1
	needleIdx := 1
	for pos := start + 1; pos < end; pos++ {
		c, class := charClassAndNormalizeRune(haystack[pos], normalize)
		if needleIdx < len(needle) && c == needle[needleIdx] {
			if out != nil {
				*out = append(*out, pos)
			}
			bonus := bonusFor(prevClass, class)
			if consecutive != 0 {
				if bonus >= bonusBoundary && bonus > firstBonus {
					firstBonus = bonus
				}
				bonus = max(max(bonus, firstBonus), bonusConsecutive)
			} else {
				firstBonus = bonus
			}
			score += scoreMatch + bonus
			inGap = false
			consecutive++
			needleIdx++
		} else {
			penalty := penaltyGapStart
			if inGap {
				penalty = penaltyGapExtension
			}
			score = subtractPenalty(score, penalty)
			inGap = true
			consecutive = 0
		}
		prevClass = class
	}
	return score
}

func reconstructOptimalPath(
	rowOffs []uint16,
	currentRow []scoreCell,
	matrix []uint8,
	width int,
	maxScoreEnd int,
	start int,
	out *[]int,
) {
	nLen := len(rowOffs)
	base := len(*out)
	*out = slices.Grow(*out, nLen)[:base+nLen]
	indices := (*out)[base:]

	lastRowOff := int(rowOffs[nLen-1])
	indices[nLen-1] = start + maxScoreEnd + lastRowOff

	cursor := len(matrix)
	rowIdx := nLen - 2
	rowOff := int(rowOffs[rowIdx])
	rowLen := width - (rowOff - rowIdx)
	row := matrix[cursor-rowLen : cursor]
	cursor -= rowLen

	col := maxScoreEnd
	relLastRowOff := lastRowOff + 1 - nLen
	matched := currentRow[col+relLastRowOff].matched
	col += lastRowOff - rowOff - 1

	for {
		if matched {
			indices[rowIdx] = start + col + rowOff
		}
		nextMatched := getMatrixCell(row[col], matched)
		if matched {
			if rowIdx == 0 {
				break
			}
			prevIdx := rowIdx - 1
			prevRowOff := int(rowOffs[prevIdx])
			prevLen := width - (prevRowOff - prevIdx)
			prevRow := matrix[cursor-prevLen : cursor]
			cursor -= prevLen
			col += rowOff - prevRowOff
			rowIdx, rowOff, row = prevIdx, prevRowOff, prevRow
		}
		col--
		matched = nextMatched
	}
}
