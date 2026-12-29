package roambackup

import (
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// Mirrors apps/p4/plugins/backup/test/messages.test.ts (`checkCatalog`).
func TestMessagesCatalog(t *testing.T) {
	if PluginName != "pi.backup" {
		t.Fatalf("PluginName = %q, want pi.backup", PluginName)
	}
	if got := PluginID("store"); got != "pi.backup.store" {
		t.Fatalf("PluginID(store) = %q, want pi.backup.store", got)
	}
	if RestoreBackupToken != "pi.backup.restore-backup" {
		t.Fatalf("RestoreBackupToken = %q, want pi.backup.restore-backup", RestoreBackupToken)
	}

	if len(Messages.Translations) == 0 {
		t.Fatal("expected at least one catalog")
	}
	own := Messages.Translations[0].Messages
	if len(own) != 51 {
		t.Fatalf("catalog key count = %d, want 51", len(own))
	}

	second := surfaces.Catalog{}
	argsFor := func(key string) []any {
		if key == MsgRestoreDevice {
			return []any{1, 1}
		}
		if _, isFunc := own[key].(surfaces.MessageFunc); isFunc {
			return []any{1}
		}
		return nil
	}

	for key, val := range own {
		if _, isFunc := val.(surfaces.MessageFunc); isFunc {
			k := key
			second[key] = surfaces.MessageFunc(func(_ *surfaces.Language, _ ...any) (string, error) {
				return "xx " + k, nil
			})
		} else {
			second[key] = "xx " + key
		}
		text, err := Messages.T(key, argsFor(key)...)
		if err != nil {
			t.Fatalf("Messages.T(%q): %v", key, err)
		}
		if len(text) == 0 || text == key {
			t.Fatalf("Messages.T(%q) = %q, want non-empty text != key", key, text)
		}
	}

	both, err := surfaces.DefineMessages(
		Messages.Namespace,
		surfaces.LocaleCatalog{Locale: "de", Catalog: second},
		surfaces.LocaleCatalog{Locale: "en", Catalog: own},
	)
	if err != nil {
		t.Fatalf("DefineMessages(de, en): %v", err)
	}
	for key := range own {
		text, err := both.T(key, argsFor(key)...)
		if err != nil {
			t.Fatalf("both.T(%q): %v", key, err)
		}
		if want := "xx " + key; text != want {
			t.Fatalf("both.T(%q) = %q, want %q", key, text, want)
		}
	}
}

func TestMessagesFormatting(t *testing.T) {
	cases := []struct {
		key  string
		args []any
		want string
	}{
		{MsgOtherTarget, []any{"s3"}, "A target of type s3"},
		{MsgRetryingWhy, []any{"offline"}, "Retrying: offline"},
		{MsgStoppedWhy, []any{"refused"}, "Stopped: refused"},
		{MsgRestoreDevice, []any{"Studio", "dev-1"}, "Studio · dev-1"},
		{MsgNoTargetType, []any{"s3"}, "There is no backup target of type s3 here."},
		{MsgBadTargetSettings, []any{"bad path"}, "These settings do not fit the backup target: bad path"},
		{MsgFolderMissing, []any{"/mnt/usb"}, "The folder /mnt/usb is not there now (a drive or share not connected?)."},
		{MsgNotAFolder, []any{"/tmp/f"}, "/tmp/f is not a folder."},
		{MsgNoAccess, []any{"/root/b"}, "PiG Roam may not write in /root/b."},
		{MsgNotAbsolute, []any{"rel/dir"}, "rel/dir is not a full path: start it at the top of the machine's file system."},
		{MsgNoBackupThere, []any{"dev-z"}, "There is no backup of dev-z here."},
	}
	for _, tc := range cases {
		got, err := Messages.T(tc.key, tc.args...)
		if err != nil {
			t.Fatalf("Messages.T(%q, %v): %v", tc.key, tc.args, err)
		}
		if got != tc.want {
			t.Fatalf("Messages.T(%q) = %q, want %q", tc.key, got, tc.want)
		}
		rendered := Messages.Render(Message(tc.key, tc.args...))
		if rendered != tc.want {
			t.Fatalf("Messages.Render(%q) = %q, want %q", tc.key, rendered, tc.want)
		}
	}

	sinceText, err := Messages.T(MsgSince, int64(1700000000000))
	if err != nil {
		t.Fatalf("Messages.T(since): %v", err)
	}
	if !strings.HasPrefix(sinceText, "Since ") || !strings.Contains(sinceText, "2023") {
		t.Fatalf("since = %q, want prefix 'Since ' and year 2023", sinceText)
	}
}

func TestOwnContractsAndIDs(t *testing.T) {
	if !CopyID("7f3a2c1e").Valid() {
		t.Fatal("expected 7f3a2c1e to be valid CopyID")
	}
	for _, bad := range []CopyID{"", "7f3a2c1", "7f3a2c1ef", "7F3A2C1E", "7f3a2c1g"} {
		if bad.Valid() {
			t.Fatalf("expected %q to be invalid CopyID", bad)
		}
	}
	if got := CopyName("s1", ""); got != "s1" {
		t.Fatalf("CopyName(s1, empty) = %q, want s1", got)
	}
	if got := CopyName("s1", "7f3a2c1e"); got != "s1.7f3a2c1e" {
		t.Fatalf("CopyName(s1, copy) = %q, want s1.7f3a2c1e", got)
	}
	if ErrNoTarget != "pi.backup.no-target" || ErrSessionGone != "pi.backup.session-gone" ||
		ErrUnreachable != "pi.backup.unreachable" || ErrInvalidTarget != "pi.backup.invalid-target" {
		t.Fatalf("unexpected error codes: %q %q %q %q", ErrNoTarget, ErrSessionGone, ErrUnreachable, ErrInvalidTarget)
	}
	if BackupKind.Name != "pi.backup.backup" {
		t.Fatalf("BackupKind.Name = %q, want pi.backup.backup", BackupKind.Name)
	}
	if BackupsList.Name != "pi.backup.list" {
		t.Fatalf("BackupsList.Name = %q, want pi.backup.list", BackupsList.Name)
	}
	if SessionBackup.Name != "pi.backup.session" {
		t.Fatalf("SessionBackup.Name = %q, want pi.backup.session", SessionBackup.Name)
	}
	if OnboardingContract.Name != "pi.backup.onboarding" {
		t.Fatalf("OnboardingContract.Name = %q, want pi.backup.onboarding", OnboardingContract.Name)
	}
}
