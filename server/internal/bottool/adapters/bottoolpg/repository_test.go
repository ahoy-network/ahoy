package bottoolpg_test

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/bottool"
	"github.com/ahoy-network/ahoy/server/internal/bottool/adapters/bottoolpg"
	"github.com/ahoy-network/ahoy/server/internal/bottool/bottooltest"
	"github.com/ahoy-network/ahoy/server/internal/database/dbtest"
	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/secretbox"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/ahoy-network/ahoy/server/internal/workspace/adapters/workspacepg"
	"github.com/jackc/pgx/v5/pgxpool"
)

func box(t *testing.T, secret string) *secretbox.Box {
	t.Helper()
	b, err := secretbox.New(strings.Repeat(secret, secretbox.MinSecretLen))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func with(t *testing.T, bots ...bottooltest.Bot) *pgxpool.Pool {
	t.Helper()
	pool := dbtest.Pool(t)
	for i, b := range bots {
		handle := "bot-" + string(rune('a'+i))
		if err := workspacepg.New(pool).Create(t.Context(), workspace.Workspace{
			ID: b.ID, Tenant: b.Tenant, Owner: identity.NewUserID(), Handle: handle, Name: handle, Bot: true,
			Visibility: workspace.VisibilityTeam, WakePolicy: workspace.WakeAnyone, Files: file.AgentsFree, Reads: workspace.ReachHere, Writes: workspace.ReachHere, Outside: workspace.OutsideThread, CreatedAt: time.Now(), UpdatedAt: time.Now(),
		}); err != nil {
			t.Fatal(err)
		}
		if b.Room.IsZero() {
			continue
		}
		if _, err := pool.Exec(t.Context(), `INSERT INTO rooms (id, tenant_id, slug, name, visibility, join_policy, kind, created_at, updated_at)
			VALUES ($1, $2, $3, $3, 'team', 'open', 'room', now(), now())`, b.Room, b.Tenant, handle); err != nil {
			t.Fatal(err)
		}
	}
	return pool
}

func TestPostgresRepositoryContract(t *testing.T) {
	dbtest.URL(t) // skip cleanly when AHOY_TEST_DATABASE_URL is unset
	bottooltest.RunRepositoryContract(t, func(t *testing.T, bots ...bottooltest.Bot) bottool.Repository {
		return bottoolpg.New(with(t, bots...), box(t, "a"))
	})
}

func TestTheAccessIsSealed(t *testing.T) {
	bot := bottooltest.Bot{Tenant: identity.NewTenantID(), ID: identity.NewWorkspaceID()}
	pool, ctx := with(t, bot), t.Context()
	repo := bottoolpg.New(pool, box(t, "a"))
	tool := bottooltest.Tool(bot.Tenant, "com.example/one", "One", time.Now())
	if err := repo.Create(ctx, tool); err != nil {
		t.Fatal(err)
	}
	c := bottool.Connection{Tenant: bot.Tenant, Bot: bot.ID, Tool: tool.ID, Values: map[string]string{"key": "in the clear"}, KeyBy: identity.NewUserID(), UpdatedAt: time.Now()}
	if err := repo.Update(ctx, c); err != nil {
		t.Fatal(err)
	}
	var sealed []byte
	if err := pool.QueryRow(ctx, `SELECT sealed FROM bot_tool_connections`).Scan(&sealed); err != nil || bytes.Contains(sealed, []byte("clear")) {
		t.Fatalf("stored %q, %v", sealed, err)
	}
	got, err := bottoolpg.New(pool, box(t, "b")).Connections(ctx, bot.Tenant, bot.ID)
	if err != nil || len(got) != 1 || len(got[0].Values) != 0 {
		t.Fatalf("with another key it is to be written again: %+v, %v", got, err)
	}
}
