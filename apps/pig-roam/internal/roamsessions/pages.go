package roamsessions

import (
	"context"
	"iter"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// Reading a named query a page at a time (`Pages`): what the start pass and the
// facts' start pass walk every row of, a batch of rows per read and nothing
// kept between pages.
// Upstream: apps/p4/plugins/sessions/pages.ts.

// PagesBatchSize is how many rows one read takes (upstream PAGE = 500).
const PagesBatchSize = 500

// PageResult is one page returned by a PagedQuery.
type PageResult[T any] struct {
	Items   []T
	Next    string
	HasNext bool
}

// PagedQuery is a named query as Pages reads it: a page of rows after a cursor.
// Upstream: apps/p4/plugins/sessions/pages.ts (`Paged`).
type PagedQuery[A, T any] interface {
	Page(ctx context.Context, args A, limit int, after *string) (PageResult[T], error)
}

// PagedQueryFunc adapts a function to PagedQuery.
type PagedQueryFunc[A, T any] func(ctx context.Context, args A, limit int, after *string) (PageResult[T], error)

// Page implements PagedQuery.
func (f PagedQueryFunc[A, T]) Page(ctx context.Context, args A, limit int, after *string) (PageResult[T], error) {
	return f(ctx, args, limit, after)
}

// Pages yields every page query answers for args, one batch of PagesBatchSize
// per read, stopping once a page returns HasNext == false or an error occurs.
// Upstream: apps/p4/plugins/sessions/pages.ts (`pages`).
func Pages[A, T any](ctx context.Context, query PagedQuery[A, T], args A) iter.Seq2[[]T, error] {
	return func(yield func([]T, error) bool) {
		var after *string
		for {
			page, err := query.Page(ctx, args, PagesBatchSize, after)
			if err != nil {
				yield(nil, err)
				return
			}
			if !yield(page.Items, nil) {
				return
			}
			if !page.HasNext {
				return
			}
			next := page.Next
			after = &next
		}
	}
}

// ForEachPage visits every page from query in order, returning the first query
// or callback error.
func ForEachPage[A, T any](ctx context.Context, query PagedQuery[A, T], args A, fn func([]T) error) error {
	for items, err := range Pages(ctx, query, args) {
		if err != nil {
			return err
		}
		if err := fn(items); err != nil {
			return err
		}
	}
	return nil
}

// PagesFromRefQuery wraps a Chord *host.ReferenceQuery as a PagedQuery and
// iterates all of its pages in batches of PagesBatchSize.
func PagesFromRefQuery(ctx context.Context, q *host.ReferenceQuery, args delta.JsonValue) iter.Seq2[[]delta.JsonValue, error] {
	return Pages(ctx, refPagedQuery{q: q}, args)
}

type refPagedQuery struct {
	q *host.ReferenceQuery
}

func (r refPagedQuery) Page(ctx context.Context, args delta.JsonValue, limit int, after *string) (PageResult[delta.JsonValue], error) {
	if r.q == nil {
		return PageResult[delta.JsonValue]{}, invalidArgs("sessions: nil reference query")
	}
	var opts contracts.QueryPageOptions
	if after != nil {
		cursor := *after
		opts.After = &cursor
	}
	res, err := r.q.Page(args, int64(limit), ctx, opts)
	if err != nil {
		return PageResult[delta.JsonValue]{}, err
	}
	var next string
	var hasNext bool
	if res.Next != nil {
		next = *res.Next
		hasNext = true
	}
	return PageResult[delta.JsonValue]{
		Items:   res.Items,
		Next:    next,
		HasNext: hasNext,
	}, nil
}
