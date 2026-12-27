package agentsessionpg_test

import (
	"sync"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/agentsession"
	"github.com/ahoy-network/ahoy/server/internal/agentsession/adapters/agentsessionpg"
	"github.com/ahoy-network/ahoy/server/internal/agentsession/agentsessionsvc"
	"github.com/ahoy-network/ahoy/server/internal/agentsession/agentsessiontest"
	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/database/dbtest"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/platform/adapters/platformoss"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/ahoy-network/ahoy/server/internal/workspace/adapters/workspacepg"
	"github.com/ahoy-network/ahoy/server/internal/workspace/workspacesvc"
)

func TestPostgresRepositoryContract(t *testing.T) {
	dbtest.URL(t) // skip cleanly when AHOY_TEST_DATABASE_URL is unset
	agentsessiontest.RunRepositoryContract(t, func(t *testing.T, workspaces []agentsessiontest.Workspace) agentsession.Repository {
		pool := dbtest.Pool(t)
		for _, w := range workspaces {
			if _, err := pool.Exec(t.Context(), `INSERT INTO workspaces (id, tenant_id, owner_id, handle, name, created_at, updated_at)
				VALUES ($1, $2, $3, $4, 'w', now(), now())`, w.ID, w.Tenant, w.Owner, "w-"+w.ID.String()[:8]); err != nil {
				t.Fatal(err)
			}
		}
		return agentsessionpg.New(pool)
	})
}

func TestAWorkspaceDeletedMeanwhileIsNotFound(t *testing.T) {
	now := time.Now()
	err := agentsessionpg.New(dbtest.Pool(t)).Add(t.Context(), agentsession.Session{
		Ref:    agentsession.Ref{ID: identity.NewAgentSessionID(), Credential: agentsession.Credential{Machine: identity.NewMachineID()}},
		Tenant: identity.NewTenantID(), Workspace: identity.NewWorkspaceID(), Owner: identity.NewUserID(), AttachedAt: now, ExpiresAt: now,
	})
	var e *errx.Error
	if !errx.As(err, &e) || e.Type != errx.TypeNotFound {
		t.Fatalf("got %v", err)
	}
}

// TestTwoSessionsNeverShareAWorkspace has sessions that swap two workspaces at
// once: none may fail, and one session ends in each at most.
func TestTwoSessionsNeverShareAWorkspace(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := t.Context()
	tx, events := database.NewRunner(pool), &eventtest.Recorder{}
	workspaces := workspacesvc.New(workspacepg.New(pool), platformoss.UnlimitedPlans{}, tx, events)
	svc := agentsessionsvc.New(agentsessionsvc.Deps{Repository: agentsessionpg.New(pool), Workspaces: workspaces, Tx: tx, Events: events})
	tenant, ann := identity.NewTenantID(), identity.NewUserID()
	var spaces []identity.WorkspaceID
	for _, handle := range []string{"backend", "laptop"} {
		w, err := workspaces.Create(ctx, tenant, ann, workspace.Create{Handle: handle, Name: handle})
		if err != nil {
			t.Fatal(err)
		}
		spaces = append(spaces, w.ID)
	}

	desk := agentsession.Credential{Machine: identity.NewMachineID()}
	last := make([]identity.WorkspaceID, 6)
	refs := make([]agentsession.Ref, len(last))
	var wg sync.WaitGroup
	for i := range refs {
		refs[i] = agentsession.Ref{ID: identity.NewAgentSessionID(), Credential: desk}
		wg.Go(func() {
			for round := range 10 {
				last[i] = spaces[(i+round)%2]
				if _, err := svc.Attach(ctx, tenant, ann, agentsession.Attach{Ref: refs[i], Workspace: last[i], Tool: "t"}); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()

	there, err := svc.List(ctx, tenant, ann)
	if err != nil || len(there) == 0 || len(there) > 2 {
		t.Fatalf("attached: %+v %v", there, err)
	}
	for i, ref := range refs {
		for _, x := range there {
			if x.Ref == ref && x.Workspace != last[i] {
				t.Fatalf("session %d ended in %s, asked for %s", i, x.Workspace, last[i])
			}
		}
	}
}
