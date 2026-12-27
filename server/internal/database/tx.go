package database

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Querier is what repositories run SQL on: the pool, or the transaction of
// the surrounding Runner.Do.
type Querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

type txKey struct{}

// Tx returns the transaction carried by ctx, if any.
func Tx(ctx context.Context) (pgx.Tx, bool) {
	tx, ok := ctx.Value(txKey{}).(pgx.Tx)
	return tx, ok
}

// Q returns the transaction carried by ctx, or pool outside of one. Every
// repository must run its SQL through it: a statement sent straight to the
// pool would silently escape the caller's transaction.
func Q(ctx context.Context, pool *pgxpool.Pool) Querier {
	if tx, ok := Tx(ctx); ok {
		return tx
	}
	return pool
}

// Runner implements txn.Runner over a pool.
type Runner struct{ pool *pgxpool.Pool }

var _ txn.Runner = Runner{}

// NewRunner returns a Runner over pool.
func NewRunner(pool *pgxpool.Pool) Runner { return Runner{pool: pool} }

// Do runs fn in one transaction, joining the one already in ctx if any. An
// error from fn is returned unchanged, after rolling back.
func (r Runner) Do(ctx context.Context, fn func(ctx context.Context) error) error {
	if _, nested := Tx(ctx); nested {
		return fn(ctx)
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return errx.Wrap(err, "begin transaction", errx.TypeInternal)
	}
	// A no-op after Commit. Detached from ctx: a cancelled request must still
	// roll back, and so must a panic in fn.
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if err := fn(context.WithValue(ctx, txKey{}, tx)); err != nil {
		return err
	}
	return errx.Wrap(tx.Commit(ctx), "commit transaction", errx.TypeInternal)
}
