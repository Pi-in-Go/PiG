package tools

// Ports computeEditsDiff of packages/coding-agent/src/core/tools/edit-diff.ts.

import (
	"context"
	"fmt"
	"os"

	"github.com/Pi-in-Go/PiG/internal/nodefs"
	"github.com/Pi-in-Go/PiG/internal/text"
	"github.com/Pi-in-Go/PiG/internal/utf8stream"
)

// EditReplacement is one exact-text replacement of an edit call.
type EditReplacement struct {
	OldText string
	NewText string
}

// EditDiffResult is upstream's EditDiffResult: the diff the edits would make and the first changed line, 0 when there is none (upstream undefined, as EditToolDetails).
type EditDiffResult struct {
	Diff             string
	FirstChangedLine int
}

// EditDiffError is upstream's EditDiffError: why the edits cannot apply.
type EditDiffError struct {
	Error string
}

// EditDiffOutcome is upstream's EditDiffResult | EditDiffError union; EditDiffResult and EditDiffError are its only members.
type EditDiffOutcome interface{ editDiffOutcome() }

func (EditDiffResult) editDiffOutcome() {}
func (EditDiffError) editDiffOutcome()  {}

// ComputeEditsDiff computes the diff the edits would make to path without
// writing it, as the upstream edit renderer previews an edit call.
func ComputeEditsDiff(path string, edits []EditReplacement, cwd string) EditDiffOutcome {
	candidates, err := readCandidates(path, cwd)
	if err != nil {
		return EditDiffError{Error: fmt.Sprintf("Could not edit file: %s. Error: %s.", path, err.Error())}
	}
	accessReadOnly := func(candidate string) error {
		file, err := nodefs.OpenFile(candidate, os.O_RDONLY, 0)
		if err != nil {
			return err
		}
		_ = file.Close()
		return nil
	}
	//portlint:allow ctxbackground ComputeEditsDiff is a synchronous TUI diff preview without a caller context
	lookup, err := findFile(context.Background(), candidates, accessReadOnly, false)
	if err != nil {
		return EditDiffError{Error: err.Error()}
	}
	shown, absolutePath := lookup.Candidate.Spelling, lookup.Candidate.AbsolutePath
	if !lookup.OK {
		return EditDiffError{Error: fmt.Sprintf("Could not edit file: %s. %s.", shown, accessErrorText(lookup.Err))}
	}
	data, err := nodefs.ReadFile(absolutePath)
	if err != nil {
		return EditDiffError{Error: err.Error()}
	}
	var decoder utf8stream.Decoder
	_, content := text.SplitBom(decoder.Decode(data, false))
	entries := make([]editEntry, len(edits))
	for i, edit := range edits {
		entries[i] = editEntry(edit)
	}
	applied, err := applyEditsToNormalizedContent(normalizeToLF(content), entries, shown)
	if err != nil {
		return EditDiffError{Error: err.Error()}
	}
	diff := generateEditDiff(shown, applied.baseContent, applied.newContent, applied.replacements, 4)
	return EditDiffResult{Diff: diff.diff, FirstChangedLine: diff.firstChangedLine}
}
