package roamthings

import "context"

// Reading a named query whole, page after page.
// Upstream: apps/p4/src/things/read-all.ts.

// ReadAllPageSize is the number of rows fetched per page by ReadAll.
const ReadAllPageSize = 1000

// QueryPage is one page returned by a NamedQuery.
type QueryPage[T any] struct {
	Items []T
	Next  *string
}

// NamedQuery fetches a page of items starting after an optional cursor.
type NamedQuery[T any, A any] interface {
	Page(ctx context.Context, args A, limit int, after *string) (QueryPage[T], error)
}

// NamedQueryFunc adapts a function to NamedQuery.
type NamedQueryFunc[T any, A any] func(ctx context.Context, args A, limit int, after *string) (QueryPage[T], error)

func (f NamedQueryFunc[T, A]) Page(ctx context.Context, args A, limit int, after *string) (QueryPage[T], error) {
	return f(ctx, args, limit, after)
}

// ReadAll reads every item of named for args, page after page, until Next is nil.
func ReadAll[T any, A any](ctx context.Context, named NamedQuery[T, A], args A) ([]T, error) {
	var items []T
	var after *string
	for {
		page, err := named.Page(ctx, args, ReadAllPageSize, after)
		if err != nil {
			return nil, err
		}
		items = append(items, page.Items...)
		if page.Next == nil {
			return items, nil
		}
		after = page.Next
	}
}
