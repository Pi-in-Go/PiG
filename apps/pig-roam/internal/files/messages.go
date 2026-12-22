package files

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// Message catalog ported from apps/p4/plugins/files/messages.ts:7-85.

// MessageKey identifies a message in the files plugin's message catalog.
type MessageKey string

const (
	MsgTitle          MessageKey = "title"
	MsgFileTitle      MessageKey = "fileTitle"
	MsgNoFile         MessageKey = "noFile"
	MsgIsFolder       MessageKey = "isFolder"
	MsgOpenFolder     MessageKey = "openFolder"
	MsgLoading        MessageKey = "loading"
	MsgEmpty          MessageKey = "empty"
	MsgMore           MessageKey = "more"
	MsgDownload       MessageKey = "download"
	MsgFolder         MessageKey = "folder"
	MsgReplaceShort   MessageKey = "replaceShort"
	MsgReplaceYes     MessageKey = "replaceYes"
	MsgSentOf         MessageKey = "sentOf"
	MsgUploadProgress MessageKey = "uploadProgress"
	MsgCancelUpload   MessageKey = "cancelUpload"
	MsgDismissUpload  MessageKey = "dismissUpload"
	MsgRetryUpload    MessageKey = "retryUpload"
	MsgUploadHere     MessageKey = "uploadHere"
	MsgFolderMenu     MessageKey = "folderMenu"
	MsgDownloadFile   MessageKey = "downloadFile"
	MsgShowMore       MessageKey = "showMore"
	MsgShowLess       MessageKey = "showLess"
	MsgFailedRetry    MessageKey = "failedRetry"
	MsgUploadRefused  MessageKey = "uploadRefused"
	MsgUploadFailed   MessageKey = "uploadFailed"
	MsgAttachRefused  MessageKey = "attachRefused"
	MsgAttachLost     MessageKey = "attachLost"
	MsgAttachAnswered MessageKey = "attachAnswered"
	MsgTooLarge       MessageKey = "tooLarge"
	MsgImageFailed    MessageKey = "imageFailed"
	MsgLoadFailed     MessageKey = "loadFailed"
	MsgMediaFailed    MessageKey = "mediaFailed"
	MsgNoPdfViewer    MessageKey = "noPdfViewer"
	MsgViewerText     MessageKey = "viewerText"
	MsgViewerPicture  MessageKey = "viewerPicture"
	MsgViewerSound    MessageKey = "viewerSound"
	MsgViewerVideo    MessageKey = "viewerVideo"
	MsgViewerPdf      MessageKey = "viewerPdf"
	MsgViewerPage     MessageKey = "viewerPage"
	MsgViewers        MessageKey = "viewers"
	MsgOpen           MessageKey = "open"
	MsgNotFound       MessageKey = "notFound"
	MsgNotFolder      MessageKey = "notFolder"
	MsgNotFile        MessageKey = "notFile"
	MsgNotPage        MessageKey = "notPage"
	MsgNoSignIn       MessageKey = "noSignIn"
	MsgNoMachine      MessageKey = "noMachine"
	MsgUnreachable    MessageKey = "unreachable"
	MsgFailed         MessageKey = "failed"
	MsgPickFolder     MessageKey = "pickFolder"
	MsgPickFile       MessageKey = "pickFile"
	MsgUseFolder      MessageKey = "useFolder"
	MsgFilter         MessageKey = "filter"
	MsgRetry          MessageKey = "retry"
	MsgNoFolders      MessageKey = "noFolders"
	MsgBrowse         MessageKey = "browse"
	MsgFileMention    MessageKey = "fileMention"
	MsgMentionFolder  MessageKey = "mentionFolder"
)

// Message builds a contracts.MessageData in the p4.files namespace.
func Message(key MessageKey, params ...any) contracts.MessageData {
	if params == nil {
		params = []any{}
	}
	return contracts.MessageData{
		Namespace: PluginName,
		Key:       string(key),
		Params:    params,
	}
}

func staticMsg(s string) func(...any) string {
	return func(...any) string { return s }
}

func oneArgFmt(format string) func(...any) string {
	return func(params ...any) string {
		var a any
		if len(params) > 0 {
			a = params[0]
		}
		return fmt.Sprintf(format, a)
	}
}

func twoArgFmt(format string) func(...any) string {
	return func(params ...any) string {
		var a, b any
		if len(params) > 0 {
			a = params[0]
		}
		if len(params) > 1 {
			b = params[1]
		}
		return fmt.Sprintf(format, a, b)
	}
}

// EnglishCatalog renders every key in the p4.files message catalog in English.
var EnglishCatalog = map[MessageKey]func(params ...any) string{
	MsgTitle:          staticMsg("Files"),
	MsgFileTitle:      staticMsg("File"),
	MsgNoFile:         staticMsg("No file is open."),
	MsgIsFolder:       staticMsg("This is a folder."),
	MsgOpenFolder:     staticMsg("Open in Files"),
	MsgLoading:        staticMsg("Loading…"),
	MsgEmpty:          staticMsg("This folder is empty."),
	MsgMore:           staticMsg("More"),
	MsgDownload:       staticMsg("Download"),
	MsgFolder:         staticMsg("Folder"),
	MsgReplaceShort:   staticMsg("Already there"),
	MsgReplaceYes:     staticMsg("Replace"),
	MsgSentOf:         twoArgFmt("%v of %v"),
	MsgUploadProgress: oneArgFmt("Uploading %v"),
	MsgCancelUpload:   oneArgFmt("Cancel the upload of %v"),
	MsgDismissUpload:  oneArgFmt("Dismiss the upload of %v"),
	MsgRetryUpload:    oneArgFmt("Try the upload of %v again"),
	MsgUploadHere:     staticMsg("Upload here…"),
	MsgFolderMenu:     oneArgFmt("More for %v"),
	MsgDownloadFile:   oneArgFmt("Download %v"),
	MsgShowMore:       staticMsg("Show more"),
	MsgShowLess:       staticMsg("Show less"),
	MsgFailedRetry:    oneArgFmt("%v · Retry"),
	MsgUploadRefused:  staticMsg("You may not upload here."),
	MsgUploadFailed:   staticMsg("The upload failed."),
	MsgAttachRefused:  staticMsg("you may not upload to this machine"),
	MsgAttachLost:     staticMsg("connection lost"),
	MsgAttachAnswered: oneArgFmt("the machine answered %v"),
	MsgTooLarge:       staticMsg("This file can't be shown here."),
	MsgImageFailed:    staticMsg("This picture can't be shown."),
	MsgLoadFailed:     staticMsg("This file can't be loaded."),
	MsgMediaFailed:    staticMsg("This file can't be played here."),
	MsgNoPdfViewer:    staticMsg("This browser can't show PDFs here. Download it to read it."),
	MsgViewerText:     staticMsg("Text"),
	MsgViewerPicture:  staticMsg("Picture"),
	MsgViewerSound:    staticMsg("Sound"),
	MsgViewerVideo:    staticMsg("Video"),
	MsgViewerPdf:      staticMsg("PDF"),
	MsgViewerPage:     staticMsg("Page"),
	MsgViewers:        staticMsg("Show as"),
	MsgOpen:           staticMsg("Open the file"),
	MsgNotFound:       staticMsg("This file or folder is not here."),
	MsgNotFolder:      staticMsg("This is not a folder."),
	MsgNotFile:        staticMsg("This is not a file."),
	MsgNotPage:        staticMsg("This is not an HTML page."),
	MsgNoSignIn:       staticMsg("Sign in again to download."),
	MsgNoMachine:      staticMsg("No machine is available to you here."),
	MsgUnreachable:    staticMsg("This machine can't be reached now."),
	MsgFailed:         oneArgFmt("The machine said: %v"),
	MsgPickFolder:     staticMsg("Pick a folder"),
	MsgPickFile:       staticMsg("Pick a file"),
	MsgUseFolder:      oneArgFmt("Use %v"),
	MsgFilter:         staticMsg("Filter"),
	MsgRetry:          staticMsg("Retry"),
	MsgNoFolders:      staticMsg("No folders here."),
	MsgBrowse:         staticMsg("Browse"),
	MsgFileMention:    staticMsg("file"),
	MsgMentionFolder:  staticMsg("Mention this folder"),
}

// RenderMessage renders msg using EnglishCatalog (or an override catalog if provided).
func RenderMessage(msg contracts.MessageData, override ...map[MessageKey]func(...any) string) string {
	key := MessageKey(msg.Key)
	for _, cat := range override {
		if fn, ok := cat[key]; ok {
			return fn(msg.Params...)
		}
	}
	if fn, ok := EnglishCatalog[key]; ok {
		return fn(msg.Params...)
	}
	return msg.Key
}
