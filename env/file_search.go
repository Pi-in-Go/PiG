// SPDX-License-Identifier: MIT

package env

// Ports packages/env/src/file-search.ts

import (
	"context"
	"math"
	"slices"

	durableenv "github.com/Pi-in-Go/PiG/durable/env"
)

// openFileSearchOver is `openFileSearchOver` of file-search.ts: a search of the absolute directory `path` through the
// daemon. It fails with `not_supported` if the daemon cannot search (a release before `searchOpen`).
func openFileSearchOver(ctx context.Context, connection *Connection, path string, options *durableenv.FileSearchOptions) (durableenv.FileSearch, error) {
	if options != nil && options.MaxEntries != nil {
		value := *options.MaxEntries
		if math.Trunc(value) != value || math.Abs(value) > maxSafeInteger || value < 1 {
			return nil, durableenv.NewFileError(durableenv.FileErrorInvalid, "maxEntries must be a positive safe integer", path, nil)
		}
	}
	if abort := abortError(ctx, path); abort != nil {
		return nil, abort
	}
	info, err := connection.Info(ctx)
	if err != nil {
		return nil, toFileError(err, path)
	}
	if !slices.Contains(info.Features, "search") {
		return nil, durableenv.NewFileError(durableenv.FileErrorNotSupported, "The pi-env daemon cannot search files; update it", path, nil)
	}
	// Fields left undefined are not sent; the daemon applies the defaults.
	request := Json{"path": path}
	if options != nil {
		if options.Gitignore != nil {
			request["gitignore"] = *options.Gitignore
		}
		if options.Exclude != nil {
			request["exclude"] = slices.Clone(options.Exclude)
		}
		if options.Defer != nil {
			request["defer"] = slices.Clone(options.Defer)
		}
		if options.MaxEntries != nil {
			request["maxEntries"] = *options.MaxEntries
		}
	}
	reply, err := connection.Request(ctx, "searchOpen", request, RequestOptions{})
	if err != nil {
		return nil, toFileError(err, path)
	}
	handle, _ := reply.JSON["handle"].(float64)
	//portlint:allow numbers handle is the daemon's u32 search handle
	return &remoteFileSearch{
		connection: connection,
		handle:     int64(handle), //portlint:allow numbers daemon wire protocol returns integer handle
		session:    reply.Session,
		path:       path,
	}, nil
}

// remoteFileSearch is a search open in one daemon session: a lost connection ends it (queries then fail; open a new one).
type remoteFileSearch struct {
	connection *Connection
	handle     int64
	session    int
	path       string
}

var _ durableenv.FileSearch = (*remoteFileSearch)(nil)

func (s *remoteFileSearch) Query(ctx context.Context, text string, options *durableenv.FileSearchQueryOptions) (durableenv.FileSearchResult, error) {
	if abort := abortError(ctx, s.path); abort != nil {
		return durableenv.FileSearchResult{}, abort
	}
	request := Json{"handle": s.handle, "query": text}
	if options != nil && options.Limit != nil {
		request["limit"] = *options.Limit
	}
	reply, err := s.connection.Request(ctx, "searchQuery", request, RequestOptions{Session: s.session})
	if err != nil {
		return durableenv.FileSearchResult{}, toFileError(err, s.path)
	}
	// The daemon's reply (docs/protocol.md `searchQuery`).
	rawMatches, _ := reply.JSON["matches"].([]any)
	matches := make([]durableenv.FileSearchMatch, 0, len(rawMatches))
	for _, item := range rawMatches {
		object, ok := item.(Json)
		if !ok {
			continue
		}
		matchPath, _ := object["path"].(string)
		dir, _ := object["dir"].(bool)
		match := durableenv.FileSearchMatch{Path: matchPath, Dir: dir}
		if rawMarks, ok := object["marks"].([]any); ok && len(rawMarks) > 0 {
			marks := make([]int, 0, len(rawMarks))
			for _, value := range rawMarks {
				if offset, ok := value.(float64); ok {
					//portlint:allow numbers marks are UTF-16 character offsets into match.Path
					marks = append(marks, int(offset))
				}
			}
			match.Marks = marks
		}
		matches = append(matches, match)
	}
	scanned, _ := reply.JSON["scanned"].(float64)
	//portlint:allow numbers scanned is the daemon's count of entries scanned so far
	return durableenv.FileSearchResult{
		Matches:   matches,
		Scanned:   int(scanned), //portlint:allow numbers daemon wire protocol returns integer scanned count
		Complete:  reply.JSON["complete"] == true,
		Truncated: reply.JSON["truncated"] == true,
	}, nil
}

func (s *remoteFileSearch) Close(_ context.Context) error {
	//portlint:allow ctxbackground upstream's close() sends close without a caller signal and ignores errors
	_, _ = s.connection.Request(context.Background(), "close", Json{"handle": s.handle}, RequestOptions{Session: s.session}) //portlint:allow ctxmapping best-effort handle cleanup must run after caller cancellation
	return nil
}
