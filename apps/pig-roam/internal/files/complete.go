package files

import (
	"context"
	"sort"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/mentions"
	"github.com/Pi-in-Go/PiG/durable/env"
)

// Single-folder path completion ported from apps/p4/plugins/files/complete.ts.

const (
	CompleteEntries = 5000
	CompleteMs      = 2000
	CompleteMax     = 20
	LinksMax        = 40
	completeBatch   = 1000
)

type rankedCompleteEntry struct {
	name  string
	path  string
	kind  env.FileKind
	score int
	last  bool
}

// CompleteIn reads folder once within CompleteEntries and CompleteMs, ranking entries by prefix
// with dotted names last unless prefix is dotted, folders first among ties, and resolves up to
// LinksMax symlinks (dropping dangling links) (complete.ts:47).
func CompleteIn(ctx context.Context, at MachineHost, folder, prefix string) (FilesCompleted, error) {
	boundCtx, cancel := context.WithTimeout(ctx, CompleteMs*time.Millisecond)
	defer cancel()

	ranked, partial, err := rankedCompleteIn(boundCtx, ctx, at, folder, prefix)
	if err != nil {
		return FilesCompleted{}, err
	}

	sort.Slice(ranked, func(i, j int) bool {
		return lessCompleteEntry(
			ranked[i].last, ranked[i].score, ranked[i].kind == env.FileKindDirectory, ranked[i].name,
			ranked[j].last, ranked[j].score, ranked[j].kind == env.FileKindDirectory, ranked[j].name,
		)
	})

	entries, err := offerCompleted(ctx, at, ranked)
	if err != nil {
		return FilesCompleted{}, err
	}
	return FilesCompleted{
		Entries: entries,
		Partial: partial,
	}, nil
}

func lessCompleteEntry(
	lastA bool, scoreA int, dirA bool, nameA string,
	lastB bool, scoreB int, dirB bool, nameB string,
) bool {
	if lastA != lastB {
		return !lastA && lastB
	}
	if scoreA != scoreB {
		return scoreA > scoreB
	}
	if dirA != dirB {
		return dirA
	}
	return nameA < nameB
}

func rankedCompleteIn(
	boundCtx context.Context,
	callerCtx context.Context,
	at MachineHost,
	folder string,
	prefix string,
) ([]rankedCompleteEntry, bool, error) {
	reader, err := at.Env.OpenDirReader(callerCtx, folder)
	if err != nil {
		return nil, false, RefusalOf(err)
	}
	defer func() {
		_ = reader.Close(context.Background())
	}()

	var ranked []rankedCompleteEntry
	last := !Dotted(prefix)
	read := 0

	for {
		asked := completeBatch
		if read >= CompleteEntries {
			asked = 1
		} else if rem := CompleteEntries - read; rem < asked {
			asked = rem
		}
		page, nerr := reader.Next(boundCtx, asked)
		if nerr != nil {
			if callerCtx.Err() != nil {
				return nil, false, callerCtx.Err()
			}
			if boundCtx.Err() != nil {
				return ranked, true, nil
			}
			return nil, false, RefusalOf(nerr)
		}
		if read >= CompleteEntries {
			return ranked, len(page.Entries) > 0 || !page.Done, nil
		}
		read += len(page.Entries)
		for _, entry := range page.Entries {
			score := 1
			if prefix != "" {
				score = mentions.RankLabel(prefix, entry.Name)
			}
			if score > 0 {
				ranked = append(ranked, rankedCompleteEntry{
					name:  entry.Name,
					path:  entry.Path,
					kind:  entry.Kind,
					score: score,
					last:  last && Dotted(entry.Name),
				})
			}
		}
		if page.Done {
			return ranked, false, nil
		}
	}
}

func offerCompleted(ctx context.Context, at MachineHost, ranked []rankedCompleteEntry) ([]FilesCompletedEntry, error) {
	type chosenItem struct {
		name  string
		kind  string
		score int
		last  bool
	}
	chosen := make([]chosenItem, 0, CompleteMax)
	links := 0

	for _, entry := range ranked {
		if len(chosen) >= CompleteMax {
			break
		}
		if entry.kind != env.FileKindSymlink {
			k := "file"
			if entry.kind == env.FileKindDirectory {
				k = "directory"
			}
			chosen = append(chosen, chosenItem{
				name:  entry.name,
				kind:  k,
				score: entry.score,
				last:  entry.last,
			})
			continue
		}
		if links >= LinksMax {
			continue
		}
		links++
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		targetKind, ok := linkKind(ctx, at, entry.path)
		if !ok {
			continue
		}
		chosen = append(chosen, chosenItem{
			name:  entry.name,
			kind:  targetKind,
			score: entry.score,
			last:  entry.last,
		})
	}

	sort.Slice(chosen, func(i, j int) bool {
		return lessCompleteEntry(
			chosen[i].last, chosen[i].score, chosen[i].kind == "directory", chosen[i].name,
			chosen[j].last, chosen[j].score, chosen[j].kind == "directory", chosen[j].name,
		)
	})

	out := make([]FilesCompletedEntry, len(chosen))
	for i, c := range chosen {
		out[i] = FilesCompletedEntry{Name: c.name, Kind: c.kind}
	}
	return out, nil
}

func linkKind(ctx context.Context, at MachineHost, path string) (string, bool) {
	real, err := at.Env.CanonicalPath(ctx, path)
	if err != nil {
		return "", false
	}
	info, err := at.Env.FileInfo(ctx, real)
	if err != nil {
		return "", false
	}
	if info.Kind == env.FileKindDirectory {
		return "directory", true
	}
	return "file", true
}
