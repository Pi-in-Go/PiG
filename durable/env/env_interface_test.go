package env_test

import (
	"context"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/durable/env"
)

type fakeFileSearch struct {
	entries []env.FileSearchMatch
	closed  bool
}

func (s *fakeFileSearch) Query(_ context.Context, text string, options *env.FileSearchQueryOptions) (env.FileSearchResult, error) {
	if s.closed {
		return env.FileSearchResult{}, env.NewFileError(env.FileErrorInvalid, "closed", "", nil)
	}
	limit := 20
	if options != nil && options.Limit != nil {
		limit = *options.Limit
	}
	var matches []env.FileSearchMatch
	for _, e := range s.entries {
		if idx := strings.Index(e.Path, text); idx >= 0 {
			m := e
			if len(text) > 0 {
				m.Marks = []int{idx}
			}
			matches = append(matches, m)
			if len(matches) == limit {
				break
			}
		}
	}
	return env.FileSearchResult{
		Matches:  matches,
		Scanned:  len(s.entries),
		Complete: true,
	}, nil
}

func (s *fakeFileSearch) Close(_ context.Context) error {
	s.closed = true
	return nil
}

func TestFileSearchInterfaceQueryAndClose(t *testing.T) {
	var fs env.FileSearch = &fakeFileSearch{
		entries: []env.FileSearchMatch{
			{Path: "src/main.go", Dir: false},
			{Path: "src/sub", Dir: true},
			{Path: "README.md", Dir: false},
		},
	}
	limit := 1
	res, err := fs.Query(context.Background(), "src", &env.FileSearchQueryOptions{Limit: &limit})
	if err != nil {
		t.Fatalf("Query failed: %v", err)
	}
	if !res.Complete || res.Scanned != 3 || len(res.Matches) != 1 || res.Matches[0].Path != "src/main.go" {
		t.Fatalf("unexpected Query result: %+v", res)
	}
	if err := fs.Close(context.Background()); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	if _, err := fs.Query(context.Background(), "src", nil); err == nil {
		t.Fatal("expected error querying closed FileSearch")
	}
}
