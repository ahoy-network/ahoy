// Package txn lets a service make several writes of its own domain, and the
// events they publish, commit or fail as a whole. The Postgres implementation
// lives in package database and carries the transaction in the context, so no
// service sees a pgx type.
//
// A transaction never spans domains: another domain reacts to an event.
package txn

import "context"

// Runner runs fn as one unit: every repository call made with the context fn
// receives commits together, or not at all when fn returns an error or panics.
// Nested calls join the outer unit. fn must not use its context from other
// goroutines, nor after it returns.
type Runner interface {
	Do(ctx context.Context, fn func(ctx context.Context) error) error
}

// Inline runs fn without a transaction, for in-memory adapters in tests. It
// does not roll back.
type Inline struct{}

var _ Runner = Inline{}

// Do implements Runner.
func (Inline) Do(ctx context.Context, fn func(ctx context.Context) error) error { return fn(ctx) }
