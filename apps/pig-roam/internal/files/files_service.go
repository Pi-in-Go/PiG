package files

import (
	"bytes"
	"context"
	"errors"
	"math"
	"sort"
	"unicode/utf8"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/durable/env"
)

// Server-side Files object implementation ported from apps/p4/plugins/files/files-object.ts.

const serviceDirReadBatch = 1000

// URLSigner signs transfer route paths for a caller's sign-in.
type URLSigner interface {
	SignURL(ctx context.Context, principal base.P4Principal, routePath string, lasts DownloadLasts) (string, error)
}

// MachineReachFunc resolves the live MachineHost for (workspace, machine).
type MachineReachFunc func(ctx context.Context, workspace base.WorkspaceId, machine base.ThingId) (MachineHost, error)

// FilesService implements the 11 methods of FilesContract for one (workspace, machine) pair.
type FilesService struct {
	Workspace base.WorkspaceId
	Machine   base.ThingId
	Reach     MachineReachFunc
	Signer    URLSigner
	Opener    FileSearchOpener
	Index     *FileIndex
}

// NewFilesService creates a FilesService with its own bounded FileIndex.
func NewFilesService(ws base.WorkspaceId, machine base.ThingId, reach MachineReachFunc, signer URLSigner, opener FileSearchOpener) *FilesService {
	return &FilesService{
		Workspace: ws,
		Machine:   machine,
		Reach:     reach,
		Signer:    signer,
		Opener:    opener,
		Index:     NewFileIndex(),
	}
}

// Close releases any open daemon index walks held by this service.
func (s *FilesService) Close() {
	if s.Index != nil {
		s.Index.Close()
	}
}

func (s *FilesService) reach(ctx context.Context) (MachineHost, error) {
	at, err := s.Reach(ctx, s.Workspace, s.Machine)
	if err != nil {
		return MachineHost{}, err
	}
	return at, nil
}

// Home returns the machine's resolved home folder path (files-object.ts:69).
func (s *FilesService) Home(ctx context.Context) (string, error) {
	at, err := s.reach(ctx)
	if err != nil {
		return "", err
	}
	return Placed(ctx, at, at.Home)
}

// Info resolves path through links and returns its FileEntry (files-object.ts:75).
func (s *FilesService) Info(ctx context.Context, path string) (FileEntry, error) {
	if !IsValidFilePath(path) {
		return FileEntry{}, data.Invalid(data.ReasonArgs, "files: invalid path", nil)
	}
	at, err := s.reach(ctx)
	if err != nil {
		return FileEntry{}, err
	}
	real, err := Placed(ctx, at, path)
	if err != nil {
		return FileEntry{}, err
	}
	info, err := at.Env.FileInfo(ctx, real)
	if err != nil {
		return FileEntry{}, RefusalOf(err)
	}
	return fileEntryOf(info), nil
}

// Entries returns one page of folder path's entries after after, folders first then byte order
// (files-object.ts:79, 161).
func (s *FilesService) Entries(ctx context.Context, path string, after *FilesCursor) (FilesPage, error) {
	if !IsValidFilePath(path) {
		return FilesPage{}, data.Invalid(data.ReasonArgs, "files: invalid path", nil)
	}
	at, err := s.reach(ctx)
	if err != nil {
		return FilesPage{}, err
	}
	real, err := Placed(ctx, at, path)
	if err != nil {
		return FilesPage{}, err
	}
	reader, err := at.Env.OpenDirReader(ctx, real)
	if err != nil {
		return FilesPage{}, RefusalOf(err)
	}
	defer func() {
		_ = reader.Close(context.Background())
	}()

	var listed []env.FileInfo
	for {
		page, nerr := reader.Next(ctx, serviceDirReadBatch)
		if nerr != nil {
			return FilesPage{}, RefusalOf(nerr)
		}
		listed = append(listed, page.Entries...)
		if page.Done {
			break
		}
	}

	sort.Slice(listed, func(i, j int) bool {
		return compareCursor(placeOfInfo(listed[i]), placeOfInfo(listed[j])) < 0
	})

	start := 0
	if after != nil {
		start = -1
		for i, item := range listed {
			if compareCursor(placeOfInfo(item), *after) > 0 {
				start = i
				break
			}
		}
	}
	if start < 0 || start >= len(listed) {
		return FilesPage{Entries: []FileEntry{}}, nil
	}
	end := start + FilesPageSize
	if end > len(listed) {
		end = len(listed)
	}
	shown := listed[start:end]
	entries := make([]FileEntry, len(shown))
	for i, item := range shown {
		entries[i] = fileEntryOf(item)
	}
	var next *FilesCursor
	if start+FilesPageSize < len(listed) && len(shown) > 0 {
		c := placeOfInfo(shown[len(shown)-1])
		next = &c
	}
	return FilesPage{Entries: entries, Next: next}, nil
}

// Search searches below folder using FileIndex if available, else SearchFiles (files-object.ts:83).
func (s *FilesService) Search(ctx context.Context, folder, query string) (FilesFound, error) {
	if !IsValidFilePath(folder) || len(query) > 200 {
		return FilesFound{}, data.Invalid(data.ReasonArgs, "files: invalid search args", nil)
	}
	at, err := s.reach(ctx)
	if err != nil {
		return FilesFound{}, err
	}
	where, err := Placed(ctx, at, folder)
	if err != nil {
		return FilesFound{}, err
	}
	if s.Index != nil && s.Opener != nil {
		if found, ok, ierr := s.Index.Search(ctx, s.Opener, where, query); ierr != nil {
			return FilesFound{}, ierr
		} else if ok {
			return found, nil
		}
	}
	return SearchFiles(ctx, at, where, query)
}

// Complete completes entries inside folder matching prefix (files-object.ts:88).
func (s *FilesService) Complete(ctx context.Context, folder, prefix string) (FilesCompleted, error) {
	if !IsValidFilePath(folder) || len(prefix) > 255 {
		return FilesCompleted{}, data.Invalid(data.ReasonArgs, "files: invalid complete args", nil)
	}
	at, err := s.reach(ctx)
	if err != nil {
		return FilesCompleted{}, err
	}
	where, err := Placed(ctx, at, folder)
	if err != nil {
		return FilesCompleted{}, err
	}
	return CompleteIn(ctx, at, where, prefix)
}

// Read reads path as UTF-8 text up to FilesTextMax bytes (without NUL), else returns download size
// (files-object.ts:92, 206).
func (s *FilesService) Read(ctx context.Context, path string) (FileContent, error) {
	if !IsValidFilePath(path) {
		return FileContent{}, data.Invalid(data.ReasonArgs, "files: invalid path", nil)
	}
	at, err := s.reach(ctx)
	if err != nil {
		return FileContent{}, err
	}
	real, err := Placed(ctx, at, path)
	if err != nil {
		return FileContent{}, err
	}
	reader, err := at.Env.OpenBinaryReader(ctx, real, &env.OpenBinaryReaderOptions{NoFollow: true})
	if err != nil {
		return FileContent{}, RefusalOf(err)
	}
	defer func() {
		_ = reader.Close(context.Background())
	}()

	info, err := reader.Info(ctx)
	if err != nil {
		return FileContent{}, RefusalOf(err)
	}
	if info.Size > FilesTextMax {
		return FileContent{Kind: "download", Size: info.Size}, nil
	}
	raw, err := reader.Read(ctx, 0, info.Size)
	if err != nil {
		return FileContent{}, RefusalOf(err)
	}
	if bytes.IndexByte(raw, 0) >= 0 || !utf8.Valid(raw) {
		return FileContent{Kind: "download", Size: info.Size}, nil
	}
	return FileContent{Kind: "text", Text: string(raw), Size: info.Size}, nil
}

// Entry checks whether name exists in folder without following the last component (files-object.ts:114).
func (s *FilesService) Entry(ctx context.Context, folder, name string) (FoundEntry, error) {
	if !IsValidFilePath(folder) || !IsValidFileName(name) {
		return FoundEntry{}, data.Invalid(data.ReasonArgs, "files: invalid entry args", nil)
	}
	at, err := s.reach(ctx)
	if err != nil {
		return FoundEntry{}, err
	}
	_, target, err := PlacedIn(ctx, at, folder, name)
	if err != nil {
		return FoundEntry{}, err
	}
	info, err := at.Env.FileInfo(ctx, target)
	if err != nil {
		var fe *env.FileError
		if errors.As(err, &fe) && fe.Code == env.FileErrorNotFound {
			return FoundEntry{Kind: "absent"}, nil
		}
		return FoundEntry{}, RefusalOf(err)
	}
	e := fileEntryOf(info)
	return FoundEntry{Kind: "present", Entry: &e}, nil
}

// Download returns a signed download URL for file path (files-object.ts:96).
func (s *FilesService) Download(ctx context.Context, principal base.P4Principal, path string, lasts DownloadLasts) (string, error) {
	if !IsValidFilePath(path) {
		return "", data.Invalid(data.ReasonArgs, "files: invalid path", nil)
	}
	if lasts == "" {
		lasts = LastsOnce
	}
	at, err := s.reach(ctx)
	if err != nil {
		return "", err
	}
	real, err := Placed(ctx, at, path)
	if err != nil {
		return "", err
	}
	info, err := at.Env.FileInfo(ctx, real)
	if err != nil {
		return "", RefusalOf(err)
	}
	if info.Kind != env.FileKindFile {
		return "", notFileError(info.Path)
	}
	return s.sign(ctx, principal, DownloadRoutePath(s.Workspace, s.Machine, info.Path), lasts)
}

// Page returns a signed static-page URL for an HTML file (files-object.ts:105).
func (s *FilesService) Page(ctx context.Context, principal base.P4Principal, path string) (string, error) {
	if !IsValidFilePath(path) {
		return "", data.Invalid(data.ReasonArgs, "files: invalid path", nil)
	}
	at, err := s.reach(ctx)
	if err != nil {
		return "", err
	}
	real, err := Placed(ctx, at, path)
	if err != nil {
		return "", err
	}
	info, err := at.Env.FileInfo(ctx, real)
	if err != nil {
		return "", RefusalOf(err)
	}
	if info.Kind != env.FileKindFile {
		return "", notFileError(info.Path)
	}
	if !IsPage(info.Name) {
		return "", notPageError(info.Path)
	}
	return s.sign(ctx, principal, PageRoutePath(s.Workspace, s.Machine, info.Path), LastsHour)
}

// Upload returns a signed single-use upload URL for name in folder (files-object.ts:122).
func (s *FilesService) Upload(ctx context.Context, principal base.P4Principal, folder, name string) (string, error) {
	if !IsValidFilePath(folder) || !IsValidFileName(name) {
		return "", data.Invalid(data.ReasonArgs, "files: invalid upload args", nil)
	}
	at, err := s.reach(ctx)
	if err != nil {
		return "", err
	}
	_, target, err := PlacedIn(ctx, at, folder, name)
	if err != nil {
		return "", err
	}
	return s.sign(ctx, principal, UploadRoutePath(s.Workspace, s.Machine, target), LastsOnce)
}

// Attach provisions a unique attachment path under UploadsFolder and returns (url, path)
// (files-object.ts:127).
func (s *FilesService) Attach(ctx context.Context, principal base.P4Principal, name string) (url, path string, err error) {
	if !IsValidFileName(name) {
		return "", "", data.Invalid(data.ReasonArgs, "files: invalid attachment name", nil)
	}
	at, err := s.reach(ctx)
	if err != nil {
		return "", "", err
	}
	_, target, err := AttachTarget(ctx, at, s.Workspace, name)
	if err != nil {
		return "", "", err
	}
	signed, err := s.sign(ctx, principal, UploadRoutePath(s.Workspace, s.Machine, target), LastsOnce)
	if err != nil {
		return "", "", err
	}
	return signed, target, nil
}

func (s *FilesService) sign(ctx context.Context, principal base.P4Principal, routePath string, lasts DownloadLasts) (string, error) {
	if principal.Kind != "person" || principal.SignIn == "" {
		return "", data.Forbidden("files: a transfer needs a sign-in", delta.JsonObjectOf("message", Message(MsgNoSignIn)))
	}
	if s.Signer == nil {
		return routePath, nil
	}
	return s.Signer.SignURL(ctx, principal, routePath, lasts)
}

func notFileError(path string) error {
	return data.Invalid(data.ReasonArgs, "files: "+path+" is no file", delta.JsonObjectOf("message", Message(MsgNotFile)))
}

func notPageError(path string) error {
	return data.Invalid(data.ReasonArgs, "files: "+path+" is no page", delta.JsonObjectOf("message", Message(MsgNotPage)))
}

func fileEntryOf(info env.FileInfo) FileEntry {
	mod := int64(math.Floor(info.MtimeMs))
	if mod < 0 {
		mod = 0
	}
	return FileEntry{
		Name:     info.Name,
		Path:     info.Path,
		Kind:     FileEntryKind(info.Kind),
		Size:     info.Size,
		Modified: base.EpochMs(mod),
	}
}

func placeOfInfo(info env.FileInfo) FilesCursor {
	return FilesCursor{
		Folder: info.Kind == env.FileKindDirectory,
		Name:   info.Name,
	}
}

func compareCursor(a, b FilesCursor) int {
	if a.Folder != b.Folder {
		if a.Folder {
			return -1
		}
		return 1
	}
	if a.Name < b.Name {
		return -1
	}
	if a.Name > b.Name {
		return 1
	}
	return 0
}
