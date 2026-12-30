package roambackup

import (
	"fmt"
	"time"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// Message keys for the backup plugin's English catalog (`pi.backup`).
// Upstream: apps/p4/plugins/backup/messages.ts.
const (
	MsgPlugin                  = "plugin"
	MsgKindTitle               = "kindTitle"
	MsgTickManage              = "tickManage"
	MsgEnabled                 = "enabled"
	MsgWhere                   = "where"
	MsgNewPlace                = "newPlace"
	MsgChooseTarget            = "chooseTarget"
	MsgOtherTarget             = "otherTarget"
	MsgClear                   = "clear"
	MsgServerStore             = "serverStore"
	MsgNotYet                  = "notYet"
	MsgSessions                = "sessions"
	MsgSynced                  = "synced"
	MsgRetrying                = "retrying"
	MsgPaused                  = "paused"
	MsgStopped                 = "stopped"
	MsgUploading               = "uploading"
	MsgRetryingWhy             = "retryingWhy"
	MsgPausedOff               = "pausedOff"
	MsgPausedNoTarget          = "pausedNoTarget"
	MsgStoppedWhy              = "stoppedWhy"
	MsgSince                   = "since"
	MsgMore                    = "more"
	MsgASession                = "aSession"
	MsgNoSession               = "noSession"
	MsgFolder                  = "folder"
	MsgRadius                  = "radius"
	MsgUseRadius               = "useRadius"
	MsgRestoreTitle            = "restoreTitle"
	MsgRestoreWhy              = "restoreWhy"
	MsgRestoreFolder           = "restoreFolder"
	MsgRestoreWhose            = "restoreWhose"
	MsgRestoreNone             = "restoreNone"
	MsgRestoreDevice           = "restoreDevice"
	MsgRestoreUnnamed          = "restoreUnnamed"
	MsgRestoreBack             = "restoreBack"
	MsgRestoreDone             = "restoreDone"
	MsgRadiusSignedOut         = "radiusSignedOut"
	MsgRadiusOtherOrganization = "radiusOtherOrganization"
	MsgNoTargetType            = "noTargetType"
	MsgBadTargetSettings       = "badTargetSettings"
	MsgMachineUnavailable      = "machineUnavailable"
	MsgFolderMissing           = "folderMissing"
	MsgNotAFolder              = "notAFolder"
	MsgNoAccess                = "noAccess"
	MsgNotAbsolute             = "notAbsolute"
	MsgInsidePiData            = "insidePiData"
	MsgNoTarget                = "noTarget"
	MsgNotNewPi                = "notNewPi"
	MsgNoBackupThere           = "noBackupThere"
	MsgRestoring               = "restoring"
)

// shortMonths holds English short month names matching Intl dateStyle:"medium".
var shortMonths = [12]string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}

// Messages is the backup plugin's English catalog, by key.
// Upstream: apps/p4/plugins/backup/messages.ts (`messages`).
var Messages = mustDefineMessages()

func mustDefineMessages() *surfaces.Messages {
	m, err := surfaces.DefineMessages(PluginName, surfaces.LocaleCatalog{
		Locale: "en",
		Catalog: surfaces.Catalog{
			MsgPlugin:                  "Backup",
			MsgKindTitle:               "Backup",
			MsgTickManage:              "Manage",
			MsgEnabled:                 "Back up this PiG Roam",
			MsgWhere:                   "Where backups go",
			MsgNewPlace:                "Another folder or machine is a new backup: every session is uploaded there whole.",
			MsgChooseTarget:            "Choose",
			MsgOtherTarget:             text1(MsgOtherTarget, func(t string) string { return "A target of type " + t }),
			MsgClear:                   "Clear",
			MsgServerStore:             "This PiG Roam's own data",
			MsgNotYet:                  "Not backed up yet",
			MsgSessions:                "Sessions",
			MsgSynced:                  "Backed up",
			MsgRetrying:                "Retrying",
			MsgPaused:                  "Paused",
			MsgStopped:                 "Stopped",
			MsgUploading:               "Uploading",
			MsgRetryingWhy:             text1(MsgRetryingWhy, func(err string) string { return "Retrying: " + err }),
			MsgPausedOff:               "Paused: backup is off",
			MsgPausedNoTarget:          "Paused: no place chosen",
			MsgStoppedWhy:              text1(MsgStoppedWhy, func(err string) string { return "Stopped: " + err }),
			MsgSince:                   surfaces.MessageFunc(sinceMessage),
			MsgMore:                    "More sessions",
			MsgASession:                "A session",
			MsgNoSession:               "This session does not exist any more.",
			MsgFolder:                  "A folder",
			MsgRadius:                  "Your Radius account",
			MsgUseRadius:               "Back up to your Radius account",
			MsgRestoreTitle:            "Restore from a backup",
			MsgRestoreWhy:              "This PiG Roam is new: it can become one of your PiG Roam instances from its backup. Where is the backup?",
			MsgRestoreFolder:           "A folder",
			MsgRestoreWhose:            "Whose backup?",
			MsgRestoreNone:             "There is no PiG Roam backup there.",
			MsgRestoreDevice:           text2(MsgRestoreDevice, func(name, device string) string { return name + " · " + device }),
			MsgRestoreUnnamed:          "A PiG Roam",
			MsgRestoreBack:             "Back",
			MsgRestoreDone:             "Restoring your PiG Roam… This page reloads once it's ready.",
			MsgRadiusSignedOut:         "This PiG Roam is not signed in to Radius now.",
			MsgRadiusOtherOrganization: "This PiG Roam is signed in to another Radius organization than the one its backups are in.",
			MsgNoTargetType:            text1(MsgNoTargetType, func(t string) string { return "There is no backup target of type " + t + " here." }),
			MsgBadTargetSettings:       text1(MsgBadTargetSettings, func(reason string) string { return "These settings do not fit the backup target: " + reason }),
			MsgMachineUnavailable:      "The machine of this folder is not reachable now.",
			MsgFolderMissing: text1(MsgFolderMissing, func(p string) string {
				return "The folder " + p + " is not there now (a drive or share not connected?)."
			}),
			MsgNotAFolder: text1(MsgNotAFolder, func(p string) string { return p + " is not a folder." }),
			MsgNoAccess:   text1(MsgNoAccess, func(p string) string { return "PiG Roam may not write in " + p + "." }),
			MsgNotAbsolute: text1(MsgNotAbsolute, func(p string) string {
				return p + " is not a full path: start it at the top of the machine's file system."
			}),
			MsgInsidePiData:  "A backup may not go inside PiG Roam's own data folder.",
			MsgNoTarget:      "Choose where backups go first.",
			MsgNotNewPi:      "This PiG Roam is not new: a restore would replace what is in it.",
			MsgNoBackupThere: text1(MsgNoBackupThere, func(dev string) string { return "There is no backup of " + dev + " here." }),
			MsgRestoring:     "A restore is already under way.",
		},
	})
	if err != nil {
		panic(fmt.Sprintf("roambackup: define messages: %v", err))
	}
	return m
}

// Message builds a backup message as data (`{namespace: "pi.backup", key, params}`).
// A key the catalog lacks, or a parameter that is no plain data, panics.
func Message(key string, params ...any) contracts.MessageData {
	return Messages.Message(key, params...)
}

func text1(key string, render func(string) string) surfaces.MessageFunc {
	return func(_ *surfaces.Language, args ...any) (string, error) {
		if len(args) < 1 {
			return "", fmt.Errorf("%s.%s: expected 1 arg, got %d", PluginName, key, len(args))
		}
		return render(textArg(args[0])), nil
	}
}

func text2(key string, render func(string, string) string) surfaces.MessageFunc {
	return func(_ *surfaces.Language, args ...any) (string, error) {
		if len(args) < 2 {
			return "", fmt.Errorf("%s.%s: expected 2 args, got %d", PluginName, key, len(args))
		}
		return render(textArg(args[0]), textArg(args[1])), nil
	}
}

func textArg(v any) string {
	if v == nil {
		return "null"
	}
	return fmt.Sprint(v)
}

// sinceMessage formats an epoch-ms timestamp with medium date and short time:
// upstream `since: (at: number) => "Since " + formatTime(at, { dateStyle: "medium", timeStyle: "short" })`.
func sinceMessage(lang *surfaces.Language, args ...any) (string, error) {
	ms, err := numberArg(args, 0)
	if err != nil {
		return "", err
	}
	at := time.UnixMilli(int64(ms))
	clock, err := surfaces.FormatTime(lang, at, &surfaces.TimeOptions{TimeStyle: surfaces.TimeStyleShort})
	if err != nil {
		return "", err
	}
	local := at.Local()
	return fmt.Sprintf("Since %s %d, %d, %s", shortMonths[local.Month()-1], local.Day(), local.Year(), clock), nil
}

func numberArg(args []any, index int) (float64, error) {
	if index >= len(args) {
		return 0, fmt.Errorf("%s: expected %d argument(s), got %d", PluginName, index+1, len(args))
	}
	switch v := args[index].(type) {
	case int:
		return float64(v), nil
	case int32:
		return float64(v), nil
	case int64:
		return float64(v), nil
	case uint:
		return float64(v), nil
	case uint32:
		return float64(v), nil
	case uint64:
		return float64(v), nil
	case float32:
		return float64(v), nil
	case float64:
		return v, nil
	}
	return 0, fmt.Errorf("%s: argument %d is %T, not a number", PluginName, index, args[index])
}
