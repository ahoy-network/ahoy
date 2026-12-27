package auditpg_test

import (
	"context"
	"strings"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/audit"
	"github.com/ahoy-network/ahoy/server/internal/audit/adapters/auditpg"
	"github.com/ahoy-network/ahoy/server/internal/audit/audittest"
	"github.com/ahoy-network/ahoy/server/internal/database/dbtest"
)

func TestPostgresRepositoryContract(t *testing.T) {
	audittest.RunRepositoryContract(t, func(t *testing.T) audit.Repository { return auditpg.New(dbtest.Pool(t)) })
}

func TestTheLogCannotBeRewritten(t *testing.T) {
	pool := dbtest.Pool(t)
	for _, sql := range []string{`UPDATE audit_events SET summary = ''`, `DELETE FROM audit_events`, `TRUNCATE audit_events`} {
		if _, err := pool.Exec(context.Background(), sql); err == nil || !strings.Contains(err.Error(), "append-only") {
			t.Errorf("%s: want the append-only error, got %v", sql, err)
		}
	}
}
