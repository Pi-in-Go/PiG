package files

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/mentions"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
)

// File mention search source ported from apps/p4/plugins/files/file-source.ts.

// FilesSearchClient is the subset of Files used by the mention source.
type FilesSearchClient interface {
	Search(ctx context.Context, folder, query string) (FilesFound, error)
	Complete(ctx context.Context, folder, prefix string) (FilesCompleted, error)
}

// FileScope configures where a search looks and how items are labelled (file-source.ts:54).
type FileScope struct {
	Kind    string  // "base" or "other"
	Working *string // for Kind == "base"
	Folder  *string // for Kind == "other"
	Hint    string  // for Kind == "other" (another workspace's name)
}

func endsMatchText(name string) bool {
	for _, r := range name {
		switch r {
		case ' ', '\t', '\n', '\r', ',', ';', ':', '!', '?', '"':
			return true
		}
	}
	return false
}

func folderLabel(label string) string {
	if strings.HasSuffix(label, "/") {
		return label
	}
	return label + "/"
}

// FileSearch builds a search function for the file mention source in scope (file-source.ts:62).
func FileSearch(
	files FilesSearchClient,
	machine base.ThingId,
	scope FileScope,
	home *HomeLookup,
	mentionFolderLabel string,
) func(ctx context.Context, query string) ([]mentions.SourceItem, error) {
	return func(ctx context.Context, query string) ([]mentions.SourceItem, error) {
		if scope.Kind == "other" {
			if IsPathQuery(query) {
				return nil, nil
			}
			return searchedElsewhere(ctx, files, machine, scope, home, query)
		}
		if IsPathQuery(query) {
			homeDir, err := home.Get(ctx)
			if err != nil {
				return nil, err
			}
			return completedSource(ctx, files, machine, query, scope.Working, homeDir, mentionFolderLabel)
		}
		var under string
		if scope.Working != nil && *scope.Working != "" {
			under = *scope.Working
		} else {
			h, err := home.Get(ctx)
			if err != nil {
				return nil, err
			}
			under = h
		}
		found, err := files.Search(ctx, under, query)
		if err != nil {
			return nil, err
		}
		items := make([]mentions.SourceItem, len(found.Files))
		for i, entry := range found.Files {
			folder := entry.Kind == "directory"
			label := entry.Path
			if folder {
				label = folderLabel(entry.Path)
			}
			item := baseSearchItem(machine, under, entry, len(found.Files)-i)
			item.Label = label
			if folder && !endsMatchText(entry.Path) {
				item.ContinueWith = label
			}
			items[i] = item
		}
		return items, nil
	}
}

func searchedElsewhere(
	ctx context.Context,
	files FilesSearchClient,
	machine base.ThingId,
	scope FileScope,
	home *HomeLookup,
	query string,
) ([]mentions.SourceItem, error) {
	var under string
	if scope.Folder != nil && *scope.Folder != "" {
		under = *scope.Folder
	} else {
		h, err := home.Get(ctx)
		if err != nil {
			return nil, err
		}
		under = h
	}
	var (
		found      FilesFound
		homeFolder string
		searchErr  error
		homeErr    error
		wg         sync.WaitGroup
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		found, searchErr = files.Search(ctx, under, query)
	}()
	go func() {
		defer wg.Done()
		homeFolder, homeErr = home.Get(ctx)
	}()
	wg.Wait()
	if searchErr != nil {
		return nil, searchErr
	}
	if homeErr != nil {
		return nil, homeErr
	}
	items := make([]mentions.SourceItem, len(found.Files))
	for i, entry := range found.Files {
		item := baseSearchItem(machine, under, entry, len(found.Files)-i)
		subjPath := FilePath(under, entry.Path)
		said := PathLabel(subjPath, nil, &homeFolder)
		if entry.Kind == "directory" {
			item.Label = folderLabel(said)
		} else {
			item.Label = said
		}
		item.Hint = scope.Hint
		items[i] = item
	}
	return items, nil
}

func baseSearchItem(machine base.ThingId, under string, entry FilesFoundEntry, score int) mentions.SourceItem {
	subj := FileSubject{Machine: machine, Path: FilePath(under, entry.Path)}
	icon := "description"
	if entry.Kind == "directory" {
		icon = "folder"
	}
	return mentions.SourceItem{
		Key:     FileKey(subj),
		Subject: delta.JsonObjectOf("machine", string(subj.Machine), "path", subj.Path),
		Icon:    icon,
		Score:   float64(score),
	}
}

func isEmptyCompletionRefusal(err error) bool {
	var ce *data.ChordError
	if !errors.As(err, &ce) {
		return false
	}
	obj, ok := ce.Details.(*delta.JsonObject)
	if !ok || obj == nil {
		return false
	}
	msgVal, ok := obj.Value("message").(*delta.JsonObject)
	if !ok || msgVal == nil {
		return false
	}
	ns, _ := msgVal.Value("namespace").(string)
	key, _ := msgVal.Value("key").(string)
	return ns == PluginName && (key == string(MsgNotFound) || key == string(MsgNotFolder))
}

func completedSource(
	ctx context.Context,
	files FilesSearchClient,
	machine base.ThingId,
	query string,
	working *string,
	homeFolder string,
	mentionFolderLabel string,
) ([]mentions.SourceItem, error) {
	start := homeFolder
	if working != nil && *working != "" {
		start = *working
	}
	step := PathStep(query, homeFolder, start)
	found, err := files.Complete(ctx, step.Folder, step.Prefix)
	if err != nil {
		if isEmptyCompletionRefusal(err) {
			return nil, nil
		}
		return nil, err
	}
	items := make([]mentions.SourceItem, 0, len(found.Entries)+1)
	for i, entry := range found.Entries {
		p := FilePath(step.Folder, entry.Name)
		folder := entry.Kind == "directory"
		said := StepLabel(p, step.Typed, start, homeFolder)
		label := said
		if folder {
			label = folderLabel(said)
		}
		typedText := step.Typed + entry.Name
		if folder {
			typedText += "/"
		}
		icon := "description"
		if folder {
			icon = "folder"
		}
		item := mentions.SourceItem{
			Key:     FileKey(FileSubject{Machine: machine, Path: p}),
			Subject: delta.JsonObjectOf("machine", string(machine), "path", p),
			Label:   label,
			Icon:    icon,
			Score:   float64(len(found.Entries) - i),
		}
		if typedText != label {
			item.Typed = typedText
		}
		if folder && !endsMatchText(entry.Name) {
			item.ContinueWith = step.Typed + entry.Name + "/"
		}
		items = append(items, item)
	}
	stepLabel := folderLabel(StepLabel(step.Folder, step.Typed, start, homeFolder))
	folderScore := 0
	if step.Prefix == "" {
		folderScore = len(found.Entries) + 1
	}
	folderItem := mentions.SourceItem{
		Key:     FileKey(FileSubject{Machine: machine, Path: step.Folder}),
		Subject: delta.JsonObjectOf("machine", string(machine), "path", step.Folder),
		Label:   stepLabel,
		Hint:    mentionFolderLabel,
		Icon:    "folder",
		Score:   float64(folderScore),
	}
	if step.Typed != stepLabel {
		folderItem.Typed = step.Typed
	}
	items = append(items, folderItem)
	return items, nil
}
