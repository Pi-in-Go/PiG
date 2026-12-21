package files

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"unicode/utf8"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/durable/env"
)

// Attachment staging and filename truncation ported from apps/p4/plugins/files/attachments.ts.

const attachmentNameMaxBytes = 255

// AttachTarget creates the workspace's uploads folder under at.Home if missing and returns
// the resolved uploads folder and unique target file path for name (attachments.ts:14).
func AttachTarget(ctx context.Context, at MachineHost, workspace base.WorkspaceId, name string) (folder, fullPath string, err error) {
	home, err := Placed(ctx, at, at.Home)
	if err != nil {
		return "", "", err
	}
	uploadsDir := Joined(home, UploadsFolder+"/"+string(workspace))
	recursive := true
	if err := at.Env.CreateDir(ctx, uploadsDir, &env.CreateDirOptions{Recursive: &recursive}); err != nil {
		return "", "", RefusalOf(err)
	}
	var raw [4]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", "", err
	}
	prefix := hex.EncodeToString(raw[:])
	return PlacedIn(ctx, at, uploadsDir, AttachedName(name, prefix))
}

// AttachedName prepends "<prefix>-" to name and caps the result at 255 UTF-8 bytes.
// It truncates the stem on whole UTF-8 rune boundaries while preserving the extension
// unless the extension itself is at least half the limit (attachments.ts:34).
func AttachedName(name, prefix string) string {
	whole := prefix + "-" + name
	if len(whole) <= attachmentNameMaxBytes {
		return whole
	}
	dot := lastIndexByte(name, '.')
	ext := ""
	if dot > 0 && len(name[dot:]) < attachmentNameMaxBytes/2 {
		ext = name[dot:]
	}
	room := attachmentNameMaxBytes - len(prefix) - 1 - len(ext)
	if room < 0 {
		room = 0
	}
	stemSource := name
	if ext != "" {
		stemSource = name[:dot]
	}
	var stem []byte
	used := 0
	for _, r := range stemSource {
		rl := utf8.RuneLen(r)
		if rl < 0 {
			rl = 1
		}
		if used+rl > room {
			break
		}
		stem = utf8.AppendRune(stem, r)
		used += rl
	}
	return prefix + "-" + string(stem) + ext
}

func lastIndexByte(s string, c byte) int {
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == c {
			return i
		}
	}
	return -1
}
