// SPDX-License-Identifier: MIT

package backup

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/Pi-in-Go/PiG/chord/next/store"
	node "github.com/Pi-in-Go/PiG/chord/sqlite/node"
)

// Bound compressed and expanded data inside the 1 GiB JSON request limit.
const (
	DefaultMaxPluginsArchiveBytes int64 = 512 << 20
	maxPluginRecordBytes                = 128 << 20
)

var BackupExclusions = []string{
	"Vault contents, secrets managed by PiG Roam, encryption and recovery keys",
	"Device identity, sign-in sessions, process locks and caches",
	"Installed plugin code, external plugin files and data outside Chord",
	"Other server state (server/store.sqlite), workspace memberships, preferences and machine settings",
	"Non-session workers and any inactive session workers whose keys cannot be recovered from hashed directories",
	"Working directories, repositories, shell state and external attachments",
	"Deleted conversations, logs, pending requests, non-Chord tables, triggers and views",
}

func PluginsStorePath(dir string) string { return filepath.Join(dir, "server", "plugins.sqlite") }

// SnapshotPluginsStore takes a single SQLite read snapshot, including committed
// WAL frames. Never remove a pre-existing file if VACUUM fails.
func SnapshotPluginsStore(ctx context.Context, src, dst string, maxBytes int64) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if _, err := os.Stat(src); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	db, err := node.OpenNodeSqliteDatabase(src, node.NodeSqliteDatabaseOptions{Mode: node.NodeSqliteReadOnly})
	if err != nil {
		return false, err
	}
	defer db.Close()
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return false, err
	}
	if err = f.Close(); err == nil {
		err = db.Run("VACUUM INTO ?", dst)
	}
	if err == nil && maxBytes > 0 {
		var st os.FileInfo
		st, err = os.Stat(dst)
		if err == nil && st.Size() > maxBytes {
			err = fmt.Errorf("snapshot exceeding limit of %d bytes", maxBytes)
		}
	}
	if err != nil {
		_ = os.Remove(dst)
		return false, fmt.Errorf("backup: snapshot plugins store: %w", err)
	}
	return true, nil
}

// Both directions enforce the same limits on the wire format, not on the size
// of SQLite pages (which can include free space). Check before publishing.
type limitedArchive struct {
	w    io.Writer
	left int64
}

func (a *limitedArchive) Write(p []byte) (int, error) {
	if int64(len(p)) > a.left {
		return 0, errors.New("plugins archive exceeding limit; stop PiG Roam and copy the entire instance directory instead")
	}
	a.left -= int64(len(p))
	return a.w.Write(p)
}

func WritePluginsArchive(ctx context.Context, src string, dst io.Writer, limit int64) (int64, error) {
	dir, err := os.MkdirTemp("", "pig-roam-plugins-*")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "plugins.sqlite")
	exists, err := SnapshotPluginsStore(ctx, src, path, 0)
	if err != nil || !exists {
		return 0, err
	}
	db, err := node.OpenNodeSqliteDatabase(path, node.NodeSqliteDatabaseOptions{})
	if err != nil {
		return 0, err
	}
	s, err := store.OpenStore(store.SqliteBackend(db), ctx, store.StoreOptions{})
	if err != nil {
		_ = db.Close()
		return 0, err
	}
	defer s.Close(context.Background())
	if s.LastSeq() == 0 {
		return 0, nil
	}
	parts := store.EncodeJsonl(store.NewStoreExport(s, ctx))
	defer parts.Close()
	z := gzip.NewWriter(&limitedArchive{dst, limit})
	plain := limitedArchive{z, limit}
	for {
		chunk, ok, err := parts.Next(ctx)
		if err != nil {
			return 0, err
		}
		if !ok {
			break
		}
		// EncodeJsonl chunks only end between records.
		if len(chunk) > maxPluginRecordBytes {
			for line := range bytes.Lines(chunk) {
				if len(line) > maxPluginRecordBytes {
					return 0, errors.New("plugin record exceeds 128 MiB; stop PiG Roam and copy the entire instance directory instead")
				}
			}
		}
		if _, err := plain.Write(chunk); err != nil {
			return 0, err
		}
	}
	return s.LastSeq(), z.Close()
}

func ExportPluginsArchive(ctx context.Context, src string, limit int64) ([]byte, bool, error) {
	if limit <= 0 {
		limit = DefaultMaxPluginsArchiveBytes
	}
	var buf bytes.Buffer
	seq, err := WritePluginsArchive(ctx, src, &buf, limit)
	if err != nil {
		return nil, false, err
	}
	return buf.Bytes(), seq > 0, nil
}

type boundedReaderSource struct {
	r    io.Reader
	left int64
	line int
	buf  [32768]byte
}

func (b *boundedReaderSource) Next(ctx context.Context) ([]byte, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	n, err := b.r.Read(b.buf[:])
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, false, err
	}
	b.left -= int64(n)
	if b.left < 0 {
		return nil, false, errors.New("decompressed plugins archive exceeds size limit")
	}
	for p := range bytes.Lines(b.buf[:n]) {
		b.line += len(p)
		if b.line > maxPluginRecordBytes {
			return nil, false, errors.New("plugin record exceeds 128 MiB")
		}
		if p[len(p)-1] == '\n' {
			b.line = 0
		}
	}
	return b.buf[:n], n > 0, nil
}
func (*boundedReaderSource) Close() error { return nil }

// A journal-mode change needs the SQLite exclusive lock and checkpoints all
// committed frames. Failure (busy, I/O, disk full) must leave the WAL alone.
func standalone(path string) error {
	db, err := node.OpenNodeSqliteDatabase(path, node.NodeSqliteDatabaseOptions{})
	if err != nil {
		return err
	}
	row, err := db.Get("PRAGMA journal_mode=DELETE")
	if err = errors.Join(err, db.Close()); err != nil {
		return err
	}
	if row["journal_mode"] != "delete" {
		return errors.New("plugins store is still in use")
	}
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if _, err := os.Lstat(path + suffix); !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("cannot replace plugins store: unresolved %s sidecar", suffix)
		}
	}
	return nil
}

// ReplacePluginsStore requires the host stopped. The recovery link lives in
// the caller's staging directory until the host has started successfully.
func ReplacePluginsStore(ctx context.Context, src, dst string) (func() error, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	old := filepath.Join(filepath.Dir(src), "previous.sqlite")
	_, err := os.Lstat(dst)
	exists := err == nil
	if exists {
		if err := standalone(dst); err != nil {
			return nil, err
		}
		if err := os.Link(dst, old); err != nil {
			return nil, err
		}
		if err := (LocalSyncFS{}).FlushDir(ctx, filepath.Dir(old)); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	} else {
		for _, suffix := range []string{"-wal", "-shm", "-journal"} {
			if _, err := os.Lstat(dst + suffix); !errors.Is(err, os.ErrNotExist) {
				return nil, fmt.Errorf("orphan plugin sidecar: %s", suffix)
			}
		}
	}
	if err := os.Rename(src, dst); err != nil {
		return nil, err
	}
	undo := func() error {
		if err := standalone(dst); err != nil {
			return err
		}
		if !exists {
			return os.Remove(dst)
		}
		if err := os.Rename(old, dst); err != nil {
			return err
		}
		return (LocalSyncFS{}).FlushDir(ctx, filepath.Dir(dst))
	}
	if err := (LocalSyncFS{}).FlushDir(ctx, filepath.Dir(dst)); err != nil {
		return nil, errors.Join(err, undo())
	}
	return undo, nil
}

func ImportPluginsArchive(ctx context.Context, raw []byte, dst string, limit int64) error {
	if limit <= 0 {
		limit = DefaultMaxPluginsArchiveBytes
	}
	if int64(len(raw)) > limit {
		return fmt.Errorf("plugins archive exceeding limit of %d bytes", limit)
	}
	return ReadPluginsArchive(ctx, bytes.NewReader(raw), dst, limit)
}
func ReadPluginsArchive(ctx context.Context, input io.Reader, dst string, limit int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	gz, err := gzip.NewReader(input)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(filepath.Dir(dst), ".plugins-restore-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "plugins.sqlite")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	db, err := node.OpenNodeSqliteDatabase(path, node.NodeSqliteDatabaseOptions{})
	if err != nil {
		return err
	}
	// ImportStore checks schema, names, columns, records, part ordering and counts.
	// No SQL, database file, or archive-provided path is installed.
	parts := store.DecodeJsonl(&boundedReaderSource{r: gz, left: limit})
	imported, err := store.ImportStore(store.SqliteBackend(db), parts, ctx, store.StoreOptions{})
	if err != nil {
		return fmt.Errorf("invalid plugins archive: %w", err)
	}
	if imported.LastSeq() == 0 {
		_ = imported.Close(context.Background())
		return errors.New("invalid empty plugin store archive")
	}
	if err := imported.Close(context.Background()); err != nil {
		return err
	}
	if err := standalone(path); err != nil {
		return err
	}
	if err := (LocalSyncFS{}).FlushFile(ctx, path); err != nil {
		return err
	}
	_, err = ReplacePluginsStore(ctx, path, dst)
	return err
}
