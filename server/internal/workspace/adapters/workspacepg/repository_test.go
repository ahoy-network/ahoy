package workspacepg_test

import (
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/database/dbtest"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/person"
	"github.com/ahoy-network/ahoy/server/internal/person/adapters/personpg"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/ahoy-network/ahoy/server/internal/workspace/adapters/workspacepg"
	"github.com/ahoy-network/ahoy/server/internal/workspace/workspacetest"
)

func TestPostgresRepositoryContract(t *testing.T) {
	dbtest.URL(t) // skip cleanly when AHOY_TEST_DATABASE_URL is unset
	workspacetest.RunRepositoryContract(t, func(t *testing.T) workspace.Repository {
		return workspacepg.New(dbtest.Pool(t))
	})
}

func TestPostgresRejectsInvalidVisibility(t *testing.T) {
	pool := dbtest.Pool(t)
	_, err := pool.Exec(t.Context(), `INSERT INTO workspaces (id, tenant_id, owner_id, handle, name, visibility, created_at, updated_at)
		VALUES (gen_random_uuid(), gen_random_uuid(), gen_random_uuid(), 'x', 'x', 'bogus', now(), now())`)
	if err == nil {
		t.Fatal("the CHECK constraint should reject an unknown visibility")
	}
}

func TestPeopleAndBotsShareTheirHandles(t *testing.T) {
	ctx, pool := t.Context(), dbtest.Pool(t)
	people, bots := personpg.New(pool), workspacepg.New(pool)
	tenant, at := identity.NewTenantID(), time.Now().UTC().Truncate(time.Microsecond)
	someone := func(handle string) person.Person {
		return person.Person{Tenant: tenant, User: identity.NewUserID(), Organization: identity.NewOrganizationID(), Handle: handle, CreatedAt: at, LastSeenAt: at}
	}
	bot := func(handle string) workspace.Workspace {
		return workspace.Workspace{
			ID: identity.NewWorkspaceID(), Tenant: tenant, Owner: identity.NewUserID(), Handle: handle, Name: handle, Bot: true,
			Visibility: workspace.VisibilityTeam, WakePolicy: workspace.WakeAnyone, Files: file.AgentsFree, Reads: workspace.ReachHere, Writes: workspace.ReachHere, Outside: workspace.OutsideThread, CreatedAt: at, UpdatedAt: at,
		}
	}
	conflict := func(what string, err error) {
		t.Helper()
		var e *errx.Error
		if !errx.As(err, &e) || e.Type != errx.TypeConflict {
			t.Fatalf("%s: want Conflict, got %v", what, err)
		}
	}
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	ann, helper := someone("ann"), bot("helper")
	if made, err := people.Create(ctx, ann); err != nil || !made {
		t.Fatalf("ann: %v %v", made, err)
	}
	ok(bots.Create(ctx, helper))
	conflict("a bot called as a person", bots.Create(ctx, bot("ann")))
	if made, err := people.Create(ctx, someone("helper")); err != nil || made {
		t.Fatalf("a person called as a bot: %v %v", made, err)
	}
	conflict("a person renamed as a bot", people.UpdateHandle(ctx, tenant, ann.User, "helper"))

	// The same person again, under another handle, takes none.
	again := ann
	again.Handle = "ann-2"
	if made, err := people.Create(ctx, again); err != nil || made {
		t.Fatalf("ann again: %v %v", made, err)
	}
	ok(bots.Create(ctx, bot("ann-2")))

	ok(people.UpdateHandle(ctx, tenant, ann.User, "annie"))
	ok(bots.Create(ctx, bot("ann")))
	helper.DeletedAt = &at
	ok(bots.Delete(ctx, helper))
	ok(people.UpdateHandle(ctx, tenant, ann.User, "helper"))
}
