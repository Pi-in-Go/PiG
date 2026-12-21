package files

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/mentions"
	"github.com/Pi-in-Go/PiG/durable/env"
)

// Recursive bounded file search ported from apps/p4/plugins/files/search.ts.

const (
	SearchBoundsEntries = 20000
	SearchBoundsMs      = 2000
	SearchMax           = 20
	searchReadBatch     = 1000
)

type listedSearchEntry struct {
	path string
	kind env.FileKind
}

type searchListing struct {
	entries   []listedSearchEntry
	truncated bool
}

type rankedSearchEntry struct {
	path  string
	kind  string
	score int
	last  bool
}

// SearchFiles lists entries below folder on at within SearchBoundsEntries and SearchBoundsMs,
// ranks them by query on their path relative to folder, puts dotted paths last unless query is dotted,
// and returns up to SearchMax results (search.ts:25).
func SearchFiles(ctx context.Context, at MachineHost, folder, query string) (FilesFound, error) {
	listing, err := listForSearch(ctx, at, folder)
	if err != nil {
		return FilesFound{}, err
	}
	last := !Dotted(query)
	var ranked []rankedSearchEntry
	for _, entry := range listing.entries {
		score := mentions.RankLabel(query, entry.path)
		if score <= 0 {
			continue
		}
		k := "file"
		if entry.kind == env.FileKindDirectory {
			k = "directory"
		}
		ranked = append(ranked, rankedSearchEntry{
			path:  entry.path,
			kind:  k,
			score: score,
			last:  last && Dotted(entry.path),
		})
	}
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].last != ranked[j].last {
			return !ranked[i].last && ranked[j].last
		}
		if ranked[i].score != ranked[j].score {
			return ranked[i].score > ranked[j].score
		}
		return ranked[i].path < ranked[j].path
	})
	if len(ranked) > SearchMax {
		ranked = ranked[:SearchMax]
	}
	out := make([]FilesFoundEntry, len(ranked))
	for i, r := range ranked {
		out[i] = FilesFoundEntry{
			Path:  r.path,
			Kind:  r.kind,
			Score: r.score,
		}
	}
	return FilesFound{
		Files:   out,
		Partial: listing.truncated,
	}, nil
}

func listForSearch(ctx context.Context, at MachineHost, folder string) (searchListing, error) {
	until := time.Now().Add(SearchBoundsMs * time.Millisecond)
	boundCtx, cancel := context.WithDeadline(ctx, until)
	defer cancel()

	maxEntries := float64(SearchBoundsEntries)
	timeoutMs := float64(SearchBoundsMs)
	listing, err := at.Env.ListFiles(boundCtx, folder, &env.ListFilesOptions{
		Exclude:    []string{"node_modules"},
		MaxEntries: &maxEntries,
		TimeoutMs:  &timeoutMs,
	})
	if err == nil {
		entries := make([]listedSearchEntry, len(listing.Entries))
		for i, e := range listing.Entries {
			entries[i] = listedSearchEntry{path: e.Path, kind: e.Kind}
		}
		return searchListing{entries: entries, truncated: listing.Truncated}, nil
	}
	if ctx.Err() != nil {
		return searchListing{}, ctx.Err()
	}
	if boundCtx.Err() != nil {
		return searchListing{truncated: true}, nil
	}
	var fe *env.FileError
	if !errors.As(err, &fe) || fe.Code != env.FileErrorNotSupported {
		return searchListing{}, RefusalOf(err)
	}
	return walkForSearch(boundCtx, ctx, at, folder, until)
}

func walkForSearch(
	boundCtx context.Context,
	callerCtx context.Context,
	at MachineHost,
	folder string,
	until time.Time,
) (searchListing, error) {
	var entries []listedSearchEntry
	folders := []string{""}
	read := 0

	for i := 0; i < len(folders); i++ {
		next := folders[i]
		target := folder
		if next != "" {
			target = Joined(folder, next)
		}
		reader, err := at.Env.OpenDirReader(boundCtx, target)
		if err != nil {
			if callerCtx.Err() != nil {
				return searchListing{}, callerCtx.Err()
			}
			if boundCtx.Err() != nil {
				return searchListing{entries: entries, truncated: true}, nil
			}
			continue
		}
		truncated, werr := readSearchDir(boundCtx, callerCtx, reader, next, until, &read, &entries, &folders)
		_ = reader.Close(context.Background())
		if werr != nil {
			return searchListing{}, werr
		}
		if truncated {
			return searchListing{entries: entries, truncated: true}, nil
		}
	}
	return searchListing{entries: entries, truncated: false}, nil
}

func readSearchDir(
	boundCtx context.Context,
	callerCtx context.Context,
	reader env.DirReader,
	relFolder string,
	until time.Time,
	read *int,
	entries *[]listedSearchEntry,
	folders *[]string,
) (bool, error) {
	for {
		if *read >= SearchBoundsEntries || !time.Now().Before(until) {
			return true, nil
		}
		batchSize := searchReadBatch
		if rem := SearchBoundsEntries - *read; rem < batchSize {
			batchSize = rem
		}
		page, err := reader.Next(boundCtx, batchSize)
		if err != nil {
			if callerCtx.Err() != nil {
				return false, callerCtx.Err()
			}
			if boundCtx.Err() != nil {
				return true, nil
			}
			return false, nil
		}
		*read += len(page.Entries)
		for _, e := range page.Entries {
			if e.Name == ".git" || e.Name == "node_modules" {
				continue
			}
			relPath := e.Name
			if relFolder != "" {
				relPath = relFolder + "/" + e.Name
			}
			*entries = append(*entries, listedSearchEntry{path: relPath, kind: e.Kind})
			if e.Kind == env.FileKindDirectory {
				*folders = append(*folders, relPath)
			}
		}
		if page.Done {
			return false, nil
		}
	}
}
