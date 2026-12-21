// Package files ports upstream apps/p4/plugins/files (contracts, workspace-root
// path containment, file types, viewer selection, indexing, search, completion,
// mention expansion, attachments, and upload/transfer staging).
package files

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/mentions"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// PluginName is the files plugin's name prefix ("p4.files").
// Upstream: apps/p4/plugins/files/plugin.ts:7.
const PluginName = "p4.files"

// PluginNamespace is the validated PluginNamespace for p4.files.
var PluginNamespace = mustPluginNamespace(PluginName)

func mustPluginNamespace(name string) base.PluginNamespace {
	ns, err := base.NewPluginNamespace(name)
	if err != nil {
		panic(err)
	}
	return ns
}

// PluginID builds a "p4.files.<short>" identifier.
func PluginID(short string) string {
	id, err := PluginNamespace.ID(short)
	if err != nil {
		panic(err)
	}
	return id
}

// Contract constants (apps/p4/plugins/files/contract.ts:122-199).
const (
	FilesTextMax   int64 = 1024 * 1024            // 1 MiB
	FilesPageSize        = 200                    // entries per page
	UploadsFolder        = ".pig-roam/uploads"    // relative to machine home
	FilesUploadMax int64 = 2 * 1024 * 1024 * 1024 // 2 GiB
)

// FilePathSchema validates a full path on a machine (contract.ts:36).
var FilePathSchema = base.MachinePathSchema

// FileNameSchema validates a single folder entry name at the schema level (contract.ts:42).
// Use IsValidFileName for full validation including '.' and '..' rejection.
var FileNameSchema = contracts.Str(contracts.Min(1), contracts.Max(255), contracts.Pattern(`^[^/\\\x00]+$`))

// IsValidFileName reports whether name is a valid single entry name:
// 1..255 bytes, no '/', '\', or NUL, and never '.' or '..' (contract.ts:42).
func IsValidFileName(name string) bool {
	if len(name) < 1 || len(name) > 255 {
		return false
	}
	if name == "." || name == ".." {
		return false
	}
	return !strings.ContainsAny(name, "/\\\x00")
}

// IsValidFilePath reports whether path is a full machine path without NUL bytes.
func IsValidFilePath(path string) bool {
	return base.IsValidFolderPath(path)
}

// FileEntryKind describes a folder entry's kind (contract.ts:45).
type FileEntryKind string

const (
	KindFile      FileEntryKind = "file"
	KindDirectory FileEntryKind = "directory"
	KindSymlink   FileEntryKind = "symlink"
)

// FileEntry is a folder entry or file metadata (contract.ts:48).
type FileEntry struct {
	Name     string        `json:"name"`
	Path     string        `json:"path"`
	Kind     FileEntryKind `json:"kind"`
	Size     int64         `json:"size"`
	Modified base.EpochMs  `json:"modified"`
}

// FilesCursor marks an entry's place in a folder's listing order (contract.ts:60).
type FilesCursor struct {
	Folder bool   `json:"folder"`
	Name   string `json:"name"`
}

// FilesPage is one page of a folder's entries (contract.ts:66).
type FilesPage struct {
	Entries []FileEntry  `json:"entries"`
	Next    *FilesCursor `json:"next,omitempty"`
}

// FileContent is a file's text or download-only indicator (contract.ts:72).
type FileContent struct {
	Kind string `json:"kind"`           // "text" or "download"
	Text string `json:"text,omitempty"` // set when Kind == "text"
	Size int64  `json:"size"`
}

// FoundEntry reports whether a name in a folder is absent or present (contract.ts:81).
type FoundEntry struct {
	Kind  string     `json:"kind"` // "absent" or "present"
	Entry *FileEntry `json:"entry,omitempty"`
}

// FilesFoundEntry is one search hit below a folder (contract.ts:92).
type FilesFoundEntry struct {
	Path  string `json:"path"`
	Kind  string `json:"kind"` // "file" or "directory"
	Score int    `json:"score"`
}

// FilesFound is the result of Files.search (contract.ts:91).
type FilesFound struct {
	Files   []FilesFoundEntry `json:"files"`
	Partial bool              `json:"partial"`
}

// FilesCompletedEntry is one completion hit inside a folder (contract.ts:104).
type FilesCompletedEntry struct {
	Name string `json:"name"`
	Kind string `json:"kind"` // "file" or "directory"
}

// FilesCompleted is the result of Files.complete (contract.ts:103).
type FilesCompleted struct {
	Entries []FilesCompletedEntry `json:"entries"`
	Partial bool                  `json:"partial"`
}

// DownloadLasts controls how long a signed download URL remains valid (contract.ts:116).
type DownloadLasts string

const (
	LastsOnce DownloadLasts = "once"
	LastsHour DownloadLasts = "hour"
	LastsDay  DownloadLasts = "day"
)

// FileSubject identifies a file or folder on a machine for FileMention (file-mention.ts:18).
type FileSubject struct {
	Machine base.ThingId `json:"machine"`
	Path    string       `json:"path"`
}

var machineSegmentRe = regexp.MustCompile(`^[^/\\?#%\s]+$`)

// ValidateFileSubject checks that raw is a valid FileSubject:
// - machine: 1..200 chars, not '.' or '..', no '/', '\', '?', '#', '%', or whitespace
// - path: 1..4096 chars, '/' or canonical '/seg(/seg)*' with no empty, '.', '..', or NUL segments
// (apps/p4/plugins/files/file-mention.ts:18-21).
func ValidateFileSubject(raw delta.JsonValue) error {
	b, err := json.Marshal(raw)
	if err != nil {
		return fmt.Errorf("files: invalid subject: %w", err)
	}
	var s FileSubject
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("files: invalid subject: %w", err)
	}
	m := string(s.Machine)
	if len(m) < 1 || len(m) > 200 || m == "." || m == ".." || !machineSegmentRe.MatchString(m) {
		return fmt.Errorf("files: invalid machine %q", m)
	}
	for _, r := range m {
		if unicode.IsSpace(r) {
			return fmt.Errorf("files: machine %q contains whitespace", m)
		}
	}
	if !isCanonicalMentionPath(s.Path) {
		return fmt.Errorf("files: invalid canonical file subject path %q", s.Path)
	}
	return nil
}

func isCanonicalMentionPath(p string) bool {
	if len(p) < 1 || len(p) > 4096 || p[0] != '/' {
		return false
	}
	if strings.IndexByte(p, 0) >= 0 {
		return false
	}
	if p == "/" {
		return true
	}
	for _, seg := range strings.Split(p[1:], "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

// FileSubjectSchema is the Chord schema for FileSubject.
var FileSubjectSchema = contracts.Obj(
	contracts.Prop("machine", contracts.Str(contracts.Min(1), contracts.Max(200))),
	contracts.Prop("path", FilePathSchema),
)

// FileMention is the mention type for files and folders (file-mention.ts:27).
var FileMention = mentions.DefineMentionType(PluginID("file"), FileSubjectSchema, ValidateFileSubject)

// FilesContract is the remote Chord contract `p4.files.files` v5 (contract.ts:132).
var FilesContract = mustFilesContract()

func mustFilesContract() *contracts.Contract {
	entryKind := contracts.OneOf("file", "directory", "symlink")
	fileEntrySchema := contracts.Obj(
		contracts.Prop("name", contracts.Str()),
		contracts.Prop("path", contracts.Str()),
		contracts.Prop("kind", entryKind),
		contracts.Prop("size", contracts.Int(contracts.Min(0))),
		contracts.Prop("modified", contracts.Int(contracts.Min(0))),
	)
	cursorSchema := contracts.Obj(
		contracts.Prop("folder", contracts.Bool()),
		contracts.Prop("name", contracts.Str(contracts.Max(4096))),
	)
	filesPageSchema := contracts.Obj(
		contracts.Prop("entries", contracts.Arr(fileEntrySchema)),
		contracts.Prop("next", contracts.Opt(cursorSchema)),
	)
	fileContentSchema := contracts.Union([]contracts.Schema{
		contracts.Obj(
			contracts.Prop("kind", contracts.Lit("text")),
			contracts.Prop("text", contracts.Str()),
			contracts.Prop("size", contracts.Int(contracts.Min(0))),
		),
		contracts.Obj(
			contracts.Prop("kind", contracts.Lit("download")),
			contracts.Prop("size", contracts.Int(contracts.Min(0))),
		),
	})
	foundEntrySchema := contracts.Union([]contracts.Schema{
		contracts.Obj(contracts.Prop("kind", contracts.Lit("absent"))),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("present")), contracts.Prop("entry", fileEntrySchema)),
	})
	filesFoundSchema := contracts.Obj(
		contracts.Prop("files", contracts.Arr(contracts.Obj(
			contracts.Prop("path", contracts.Str()),
			contracts.Prop("kind", contracts.OneOf("file", "directory")),
			contracts.Prop("score", contracts.Int(contracts.Min(0))),
		))),
		contracts.Prop("partial", contracts.Bool()),
	)
	filesCompletedSchema := contracts.Obj(
		contracts.Prop("entries", contracts.Arr(contracts.Obj(
			contracts.Prop("name", contracts.Str()),
			contracts.Prop("kind", contracts.OneOf("file", "directory")),
		))),
		contracts.Prop("partial", contracts.Bool()),
	)
	downloadLastsSchema := contracts.OneOf("once", "hour", "day")
	admission := contracts.Obj()

	c, err := contracts.Remote(PluginID("files"), contracts.RemoteDeclaration{
		Version: 5,
		Params: contracts.Params{
			contracts.Prop("workspace", contracts.Str(contracts.Min(1))),
			contracts.Prop("machine", contracts.Str(contracts.Min(1))),
		},
		HostAddress: func(_ *delta.JsonObject) (contracts.Address, error) {
			return base.ServerAddress(), nil
		},
		Admission: &admission,
		Methods: []contracts.RemoteMethodEntry{
			contracts.Meth("home", contracts.NewMethod(contracts.Obj(), FilePathSchema)),
			contracts.Meth("info", contracts.NewMethod(contracts.Obj(contracts.Prop("path", FilePathSchema)), fileEntrySchema)),
			contracts.Meth("entries", contracts.NewMethod(contracts.Obj(
				contracts.Prop("path", FilePathSchema),
				contracts.Prop("after", contracts.Opt(cursorSchema)),
			), filesPageSchema)),
			contracts.Meth("search", contracts.NewMethod(contracts.Obj(
				contracts.Prop("folder", FilePathSchema),
				contracts.Prop("query", contracts.Str(contracts.Max(200))),
			), filesFoundSchema)),
			contracts.Meth("complete", contracts.NewMethod(contracts.Obj(
				contracts.Prop("folder", FilePathSchema),
				contracts.Prop("prefix", contracts.Str(contracts.Max(255), contracts.Pattern(`^[^/]*$`))),
			), filesCompletedSchema)),
			contracts.Meth("read", contracts.NewMethod(contracts.Obj(contracts.Prop("path", FilePathSchema)), fileContentSchema)),
			contracts.Meth("download", contracts.NewMethod(contracts.Obj(
				contracts.Prop("path", FilePathSchema),
				contracts.Prop("lasts", contracts.Opt(downloadLastsSchema)),
			), contracts.Obj(contracts.Prop("url", contracts.Str())))),
			contracts.Meth("page", contracts.NewMethod(contracts.Obj(contracts.Prop("path", FilePathSchema)), contracts.Obj(contracts.Prop("url", contracts.Str())))),
			contracts.Meth("upload", contracts.NewMethod(contracts.Obj(
				contracts.Prop("folder", FilePathSchema),
				contracts.Prop("name", FileNameSchema),
			), contracts.Obj(contracts.Prop("url", contracts.Str())))),
			contracts.Meth("attach", contracts.NewMethod(contracts.Obj(contracts.Prop("name", FileNameSchema)), contracts.Obj(
				contracts.Prop("url", contracts.Str()),
				contracts.Prop("path", FilePathSchema),
			))),
			contracts.Meth("entry", contracts.NewMethod(contracts.Obj(
				contracts.Prop("folder", FilePathSchema),
				contracts.Prop("name", FileNameSchema),
			), foundEntrySchema)),
		},
	})
	if err != nil {
		panic(fmt.Sprintf("files: define FilesContract: %v", err))
	}
	return c
}
