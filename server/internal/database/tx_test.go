package database_test

import (
	"context"
	"errors"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/database/dbtest"
	"github.com/jackc/pgx/v5/pgxpool"
)

func notes(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM notes`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestRunner(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.Pool(t)
	if _, err := pool.Exec(ctx, `CREATE TABLE notes (body text NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	runner := database.NewRunner(pool)
	insert := func(ctx context.Context) error {
		_, err := database.Q(ctx, pool).Exec(ctx, `INSERT INTO notes VALUES ('x')`)
		return err
	}
	boom := errors.New("boom")

	t.Run("commits and is invisible until then", func(t *testing.T) {
		before := notes(t, pool)
		err := runner.Do(ctx, func(ctx context.Context) error {
			if err := insert(ctx); err != nil {
				return err
			}
			if got := notes(t, pool); got != before {
				t.Errorf("uncommitted row visible outside: %d", got)
			}
			return nil
		})
		if err != nil || notes(t, pool) != before+1 {
			t.Fatalf("commit: %v, %d rows", err, notes(t, pool))
		}
	})

	t.Run("an error rolls back and is returned unchanged", func(t *testing.T) {
		before := notes(t, pool)
		err := runner.Do(ctx, func(ctx context.Context) error {
			_ = insert(ctx)
			return boom
		})
		if !errors.Is(err, boom) || notes(t, pool) != before {
			t.Fatalf("rollback: %v, %d rows", err, notes(t, pool))
		}
	})

	t.Run("nested joins the outer transaction", func(t *testing.T) {
		before := notes(t, pool)
		err := runner.Do(ctx, func(ctx context.Context) error {
			if err := runner.Do(ctx, insert); err != nil {
				return err
			}
			return boom
		})
		if !errors.Is(err, boom) || notes(t, pool) != before {
			t.Fatalf("the inner unit must not commit on its own: %v, %d rows", err, notes(t, pool))
		}
	})

	t.Run("a panic rolls back and frees the connection", func(t *testing.T) {
		before := notes(t, pool)
		func() {
			defer func() { _ = recover() }()
			_ = runner.Do(ctx, func(ctx context.Context) error {
				_ = insert(ctx)
				panic("boom")
			})
		}()
		if notes(t, pool) != before || pool.Stat().AcquiredConns() != 0 {
			t.Fatalf("after panic: %d rows, %d connections held", notes(t, pool), pool.Stat().AcquiredConns())
		}
	})

	t.Run("a cancelled context does not commit", func(t *testing.T) {
		before := notes(t, pool)
		cctx, cancel := context.WithCancel(ctx)
		err := runner.Do(cctx, func(ctx context.Context) error {
			err := insert(ctx)
			cancel()
			return err
		})
		if err == nil || notes(t, pool) != before {
			t.Fatalf("cancelled: %v, %d rows", err, notes(t, pool))
		}
	})
}
