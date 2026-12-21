package files

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/mentions"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/durable/env"
)

// File mention worker expansion ported from apps/p4/plugins/files/file-expansion.ts.

const (
	FolderNamesMax = 200
	ImageMaxBytes  = 20 * 1024 * 1024
	signatureBytes = 12
)

// Model-facing reasons and notes (file-expansion.ts:38, 70, 73, 111-112).
var (
	ElsewhereNote   = "it lives on another machine than where this conversation's tools run; to use your tools on it, move your location there with " + mentions.AgentTool("p4.sessions.session", "edit")
	NoWorkReason    = "on a machine this session's agents may not work on; a person can give them Work there"
	NoMachineReason = "this conversation has no machine to read it with"
)

const (
	mentionNotFound   = "not found on the machine"
	mentionUnreadable = "the machine could not read it"
)

// FileExpander implements mentions.MentionTypeWorker for FileMention (file-expansion.ts:46).
type FileExpander struct{}

type fileReader struct {
	kind   string // "tools", "elsewhere", "unavailable"
	env    env.ExecutionEnv
	reason string
}

func decodeFileSubject(raw delta.JsonValue) (FileSubject, error) {
	b, err := json.Marshal(raw)
	if err != nil {
		return FileSubject{}, err
	}
	var s FileSubject
	if err := json.Unmarshal(b, &s); err != nil {
		return FileSubject{}, err
	}
	return s, nil
}

func readerOf(ctx context.Context, subj FileSubject, at mentions.ExpandAt) (fileReader, error) {
	var tools *mentions.ToolsAt
	if at.Tools != nil {
		t, err := at.Tools(ctx)
		if err != nil {
			return fileReader{}, err
		}
		tools = t
	}
	if tools != nil && tools.Location.Machine == subj.Machine {
		return fileReader{kind: "tools", env: tools.Env}, nil
	}
	folder := base.FolderPath(path.Dir(subj.Path))
	if at.EnvAt != nil {
		e, err := at.EnvAt(ctx, harness.Location{Machine: subj.Machine, Folder: folder})
		if err != nil {
			return fileReader{}, err
		}
		if e != nil {
			return fileReader{kind: "elsewhere", env: e}, nil
		}
	}
	if tools == nil {
		return fileReader{kind: "unavailable", reason: NoMachineReason}, nil
	}
	return fileReader{kind: "unavailable", reason: NoWorkReason}, nil
}

// Available reports whether the session's agents can read subject now (file-expansion.ts:47).
func (FileExpander) Available(ctx context.Context, raw delta.JsonValue, at mentions.ExpandAt) (mentions.Availability, error) {
	subj, err := decodeFileSubject(raw)
	if err != nil {
		return mentions.Availability{Kind: mentions.AvailabilityUnavailable}, err
	}
	r, err := readerOf(ctx, subj, at)
	if err != nil {
		return mentions.Availability{Kind: mentions.AvailabilityUnavailable}, err
	}
	if r.kind == "unavailable" {
		return mentions.Availability{Kind: mentions.AvailabilityUnavailable}, nil
	}
	return mentions.Availability{Kind: mentions.AvailabilityReadable}, nil
}

// Expand reads a mentioned file or folder through the conversation's tools env or the agents' env there
// (file-expansion.ts:49).
func (FileExpander) Expand(ctx context.Context, raw delta.JsonValue, at mentions.ExpandAt, budget mentions.Budget) (mentions.Expanded, error) {
	subj, err := decodeFileSubject(raw)
	if err != nil {
		return mentions.Expanded{}, err
	}
	r, err := readerOf(ctx, subj, at)
	if err != nil {
		return mentions.Expanded{}, err
	}
	if r.kind == "unavailable" {
		return mentions.Expanded{Kind: mentions.ExpandedUnavailable, Reason: r.reason}, nil
	}
	attrs := []mentions.Attribute{
		{Name: "machine", Value: string(subj.Machine)},
		{Name: "path", Value: subj.Path},
	}
	if r.kind != "tools" {
		attrs = append(attrs, mentions.Attribute{Name: "note", Value: ElsewhereNote})
	}
	return expandFilePath(ctx, r.env, subj.Path, attrs, budget), nil
}

func expandFilePath(ctx context.Context, e env.ExecutionEnv, targetPath string, attrs []mentions.Attribute, budget mentions.Budget) mentions.Expanded {
	real, err := e.CanonicalPath(ctx, targetPath)
	if err != nil {
		return failedMentionOf(err)
	}
	info, err := e.FileInfo(ctx, real)
	if err != nil {
		return failedMentionOf(err)
	}
	if info.Kind == env.FileKindDirectory {
		return expandFolder(ctx, e, real, attrs)
	}
	return expandRegularFile(ctx, e, real, targetPath, budget, attrs)
}

func failedMentionOf(err error) mentions.Expanded {
	var fe *env.FileError
	if errors.As(err, &fe) && fe.Code == env.FileErrorNotFound {
		return mentions.Expanded{Kind: mentions.ExpandedFailed, Reason: mentionNotFound}
	}
	return mentions.Expanded{Kind: mentions.ExpandedFailed, Reason: mentionUnreadable}
}

func expandFolder(ctx context.Context, e env.ExecutionEnv, dirPath string, attrs []mentions.Attribute) mentions.Expanded {
	listed, err := e.ListDir(ctx, dirPath)
	if err != nil {
		return mentions.Expanded{Kind: mentions.ExpandedFailed, Reason: mentionUnreadable}
	}
	sort.Slice(listed, func(i, j int) bool {
		di := listed[i].Kind == env.FileKindDirectory
		dj := listed[j].Kind == env.FileKindDirectory
		if di != dj {
			return di
		}
		return listed[i].Name < listed[j].Name
	})
	names := make([]string, len(listed))
	for i, item := range listed {
		if item.Kind == env.FileKindDirectory {
			names[i] = item.Name + "/"
		} else {
			names[i] = item.Name
		}
	}
	shown := names
	if len(shown) > FolderNamesMax {
		shown = names[:FolderNamesMax]
	}
	text := "(empty folder)"
	if len(shown) > 0 {
		text = strings.Join(shown, "\n")
	}
	left := len(names) - len(shown)
	exp := mentions.Expanded{
		Kind:       mentions.ExpandedOK,
		Attributes: attrs,
		Content:    []mentions.ContentBlock{mentions.TextBlock(text)},
	}
	if left > 0 {
		exp.Cut = fmt.Sprintf("%d more entries; list them with your tools (%s)", left, dirPath)
	}
	return exp
}

func expandRegularFile(
	ctx context.Context,
	e env.ExecutionEnv,
	realPath string,
	namedPath string,
	budget mentions.Budget,
	attrs []mentions.Attribute,
) mentions.Expanded {
	reader, err := e.OpenBinaryReader(ctx, realPath, nil)
	if err != nil {
		return failedMentionOf(err)
	}
	defer func() {
		_ = reader.Close(context.Background())
	}()

	info, err := reader.Info(ctx)
	if err != nil {
		return failedMentionOf(err)
	}
	size := info.Size
	headLen := size
	if headLen > signatureBytes {
		headLen = signatureBytes
	}
	head, err := reader.Read(ctx, 0, headLen)
	if err != nil {
		return failedMentionOf(err)
	}
	var imgMIME string
	if budget.Images > 0 && size <= ImageMaxBytes {
		imgMIME = detectImageMIME(head)
	}
	readLen := size
	if imgMIME == "" && int64(budget.Bytes) < readLen {
		readLen = int64(budget.Bytes)
	}
	raw, err := reader.Read(ctx, 0, readLen)
	if err != nil {
		return failedMentionOf(err)
	}
	if imgMIME != "" {
		return mentions.Expanded{
			Kind:       mentions.ExpandedOK,
			Attributes: attrs,
			Content: []mentions.ContentBlock{
				mentions.ImageBlock(base64.StdEncoding.EncodeToString(raw), imgMIME),
			},
		}
	}
	return expandTextBytes(raw, size, namedPath, budget, attrs)
}

func detectImageMIME(head []byte) string {
	if len(head) >= 8 && bytes.Equal(head[:8], []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}) {
		return "image/png"
	}
	if len(head) >= 3 && head[0] == 0xff && head[1] == 0xd8 && head[2] == 0xff {
		return "image/jpeg"
	}
	if len(head) >= 6 && (bytes.Equal(head[:6], []byte("GIF87a")) || bytes.Equal(head[:6], []byte("GIF89a"))) {
		return "image/gif"
	}
	if len(head) >= 12 && bytes.Equal(head[:4], []byte("RIFF")) && bytes.Equal(head[8:12], []byte("WEBP")) {
		return "image/webp"
	}
	return ""
}

func expandTextBytes(raw []byte, size int64, namedPath string, budget mentions.Budget, attrs []mentions.Attribute) mentions.Expanded {
	decoded, ok := decodeUTF8Stream(raw, int64(len(raw)) < size)
	if !ok {
		return mentions.Expanded{
			Kind:       mentions.ExpandedOK,
			Attributes: attrs,
			Cut:        fmt.Sprintf("a binary file of %d bytes; not shown", size),
		}
	}
	lines := strings.Split(decoded, "\n")
	shownLines := lines
	if budget.Lines >= 0 && len(shownLines) > budget.Lines {
		shownLines = lines[:budget.Lines]
	}
	shown := strings.Join(shownLines, "\n")
	whole := int64(len(raw)) == size && (budget.Lines < 0 || len(lines) <= budget.Lines)
	var content []mentions.ContentBlock
	if shown != "" {
		content = []mentions.ContentBlock{mentions.TextBlock(shown)}
	}
	if whole {
		return mentions.Expanded{
			Kind:       mentions.ExpandedOK,
			Attributes: attrs,
			Content:    content,
		}
	}
	count := len(lines)
	if budget.Lines >= 0 && budget.Lines < count {
		count = budget.Lines
	}
	return mentions.Expanded{
		Kind:       mentions.ExpandedOK,
		Attributes: attrs,
		Content:    content,
		Cut:        fmt.Sprintf("the file goes on after line %d; read the rest with your read tool (%s)", count, namedPath),
	}
}

func decodeUTF8Stream(raw []byte, more bool) (string, bool) {
	if bytes.IndexByte(raw, 0) >= 0 {
		return "", false
	}
	data := raw
	if more && len(data) > 0 {
		// Drop up to 3 trailing bytes if they form an incomplete multi-byte UTF-8 character.
		cut := len(data)
		for back := 1; back <= 3 && back <= len(data); back++ {
			b := data[len(data)-back]
			if b < 0x80 {
				break
			}
			if b >= 0xC0 {
				if !utf8.FullRune(data[len(data)-back:]) {
					cut = len(data) - back
				}
				break
			}
		}
		data = data[:cut]
	}
	if !utf8.Valid(data) {
		return "", false
	}
	return string(data), true
}
