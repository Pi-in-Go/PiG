package backup

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	chordsync "github.com/Pi-in-Go/PiG/chord/sync"
	"github.com/google/uuid"
)

const deviceFileName = "backup-device.json"

type deviceFilePayload struct {
	Device string `json:"device"`
}

// ReadOrCreateDeviceID reads this Pi installation's DeviceID from
// `<dataDir>/backup-device.json`, or creates and atomically persists a new UUID
// (write temp -> fsync -> rename -> fsync dir).
// Missing or malformed/corrupt files get a fresh DeviceID; unexpected I/O errors fail.
// Upstream: apps/p4/plugins/backup/device.ts:46-78.
func ReadOrCreateDeviceID(dataDir string) (DeviceID, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return "", err
	}
	fullPath := filepath.Join(dataDir, deviceFileName)
	raw, err := os.ReadFile(fullPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if err == nil {
		var payload deviceFilePayload
		if json.Unmarshal(raw, &payload) == nil && payload.Device != "" {
			return DeviceID(payload.Device), nil
		}
	}
	id := DeviceID(uuid.NewString())
	if err := atomicWriteFile(dataDir, deviceFileName, mustMarshalJSON(deviceFilePayload{Device: string(id)})); err != nil {
		return "", err
	}
	return id, nil
}

func atomicWriteFile(dir, name string, data []byte) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmpPath := filepath.Join(dir, name+".tmp")
	finalPath := filepath.Join(dir, name)
	f, err := os.OpenFile(tmpPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		return err
	}
	// Best-effort directory sync (may return EINVAL on some filesystems/Windows).
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}

func mustMarshalJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

// LocalSyncFS implements chordsync.SyncFileSystem over the local OS filesystem.
type LocalSyncFS struct{}

var _ chordsync.SyncFileSystem = LocalSyncFS{}

func (LocalSyncFS) JoinPath(_ context.Context, parts []string) (string, error) {
	return filepath.Join(parts...), nil
}

func (fs LocalSyncFS) ReadTextFile(ctx context.Context, path string) (string, error) {
	b, err := fs.ReadBinaryFile(ctx, path)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func (LocalSyncFS) ReadBinaryFile(ctx context.Context, path string) (b []byte, err error) {
	err = retrySharing(ctx, func() error {
		b, err = os.ReadFile(path)
		return err
	})
	return b, err
}

type localFileReader struct {
	f *os.File
}

func (r *localFileReader) Read(_ context.Context, offset, length int64) ([]byte, error) {
	buf := make([]byte, length)
	n, err := r.f.ReadAt(buf, offset)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	return buf[:n], nil
}

func (r *localFileReader) Close(_ context.Context) error {
	return r.f.Close()
}

func (LocalSyncFS) OpenBinaryReader(ctx context.Context, path string, _ *chordsync.OpenBinaryReaderOptions) (chordsync.SyncFileReader, error) {
	var f *os.File
	if err := retrySharing(ctx, func() (err error) {
		f, err = os.Open(path)
		return err
	}); err != nil {
		return nil, err
	}
	return &localFileReader{f: f}, nil
}

func (LocalSyncFS) WriteFile(_ context.Context, path string, content []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, content, 0o600)
}

func (LocalSyncFS) AppendFile(_ context.Context, path string, content []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	_, werr := f.Write(content)
	cerr := f.Close()
	if werr != nil {
		return werr
	}
	return cerr
}

func (LocalSyncFS) FlushFile(_ context.Context, path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		// Fall back to read-only open if O_RDWR fails on read-only handles.
		f, err = os.Open(path)
		if err != nil {
			return err
		}
	}
	err = f.Sync()
	_ = f.Close()
	return err
}

func (LocalSyncFS) FlushDir(_ context.Context, path string) error {
	d, err := os.Open(path)
	if err != nil {
		return err
	}
	err = d.Sync()
	cerr := d.Close()
	if err != nil && runtime.GOOS != "windows" {
		return err
	}
	return cerr
}

func (LocalSyncFS) RenameFile(_ context.Context, sourcePath, destinationPath string) error {
	return os.Rename(sourcePath, destinationPath)
}

func (LocalSyncFS) ListDir(_ context.Context, path string) ([]chordsync.SyncFileInfo, error) {
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	out := make([]chordsync.SyncFileInfo, 0, len(entries))
	for _, e := range entries {
		kind := chordsync.SyncFile
		if e.IsDir() {
			kind = chordsync.SyncDirectory
		} else if e.Type()&fs.ModeSymlink != 0 {
			kind = chordsync.SyncSymlink
		}
		out = append(out, chordsync.SyncFileInfo{Name: e.Name(), Kind: kind})
	}
	return out, nil
}

func (LocalSyncFS) CreateDir(_ context.Context, path string, recursive bool) error {
	if recursive {
		return os.MkdirAll(path, 0o700)
	}
	return os.Mkdir(path, 0o700)
}

func (LocalSyncFS) Remove(_ context.Context, path string, recursive, force bool) error {
	var err error
	if recursive {
		err = os.RemoveAll(path)
	} else {
		err = os.Remove(path)
	}
	if err != nil && force && errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// isSubPath reports whether path equals dir or is strictly inside dir.
func isSubPath(path, dir string) bool {
	p := filepath.Clean(path)
	d := filepath.Clean(dir)
	if p == d {
		return true
	}
	sep := string(filepath.Separator)
	if !strings.HasSuffix(d, sep) {
		d += sep
	}
	return strings.HasPrefix(p, d)
}
