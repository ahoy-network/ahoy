package contextdocpg_test

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/contextdoc"
	"github.com/ahoy-network/ahoy/server/internal/contextdoc/adapters/contextdocpg"
	"github.com/ahoy-network/ahoy/server/internal/contextdoc/contextdocsvc"
	"github.com/ahoy-network/ahoy/server/internal/contextdoc/contextdoctest"
	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/database/dbtest"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/person/adapters/personmem"
	"github.com/ahoy-network/ahoy/server/internal/person/personsvc"
	"github.com/ahoy-network/ahoy/server/internal/platform/adapters/platformoss"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/room/adapters/roompg"
	"github.com/ahoy-network/ahoy/server/internal/room/roomsvc"
	"github.com/ahoy-network/ahoy/server/internal/team/adapters/teamfake"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/ahoy-network/ahoy/server/internal/workspace/adapters/workspacepg"
	"github.com/ahoy-network/ahoy/server/internal/workspace/workspacesvc"
	"github.com/jackc/pgx/v5/pgxpool"
)

func addDoc(t *testing.T, pool *pgxpool.Pool, doc contextdoc.Doc) {
	t.Helper()
	var err error
	if doc.Room.IsZero() {
		at := time.Now()
		err = workspacepg.New(pool).Create(t.Context(), workspace.Workspace{
			ID: doc.Workspace, Tenant: doc.Tenant, Owner: identity.NewUserID(), Handle: "w-" + doc.Workspace.String()[:8], Name: "Agent",
			Files: file.AgentsFree, Visibility: workspace.VisibilityPrivate, WakePolicy: workspace.WakeAnyone, CreatedAt: at, UpdatedAt: at,
		})
	} else {
		r := room.New(doc.Tenant, room.Settings{Slug: "r-" + doc.Room.String()[:8], Name: "Room"}, time.Now())
		r.ID = doc.Room
		err = roompg.New(pool).Create(t.Context(), r)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func TestPostgresRepositoryContract(t *testing.T) {
	dbtest.URL(t) // skip cleanly when AHOY_TEST_DATABASE_URL is unset
	contextdoctest.RunRepositoryContract(t, func(t *testing.T) (contextdoc.Repository, func(contextdoc.Doc)) {
		pool := dbtest.Pool(t)
		return contextdocpg.New(pool), func(doc contextdoc.Doc) { addDoc(t, pool, doc) }
	})
}

func is(err error, want errx.Type) bool {
	var ex *errx.Error
	return errors.As(err, &ex) && ex.Type == want
}

func TestLockNeedsTheRoomOrWorkspace(t *testing.T) {
	pool := dbtest.Pool(t)
	repo, tenant := contextdocpg.New(pool), identity.NewTenantID()
	for name, doc := range map[string]contextdoc.Doc{
		"room":      contextdoc.OfRoom(tenant, identity.NewRoomID()),
		"workspace": contextdoc.OfWorkspace(tenant, identity.NewWorkspaceID()),
	} {
		section := doc.Sections()[0]
		if _, err := repo.Lock(t.Context(), doc, section); !is(err, errx.TypeNotFound) {
			t.Errorf("%s that does not exist: %v", name, err)
		}
		addDoc(t, pool, doc)
		stranger := doc
		stranger.Tenant = identity.NewTenantID()
		if _, err := repo.Lock(t.Context(), stranger, section); !is(err, errx.TypeNotFound) {
			t.Errorf("%s of another tenant: %v", name, err)
		}
		if _, err := repo.Lock(t.Context(), doc, section); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// TestOneOfManyWins has everyone write on the same base at once: one gets in,
// the rest hear about it, and the room can be deleted with its context.
func TestOneOfManyWins(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := t.Context()
	tx, events, plans := database.NewRunner(pool), &eventtest.Recorder{}, platformoss.UnlimitedPlans{}
	workspaces := workspacesvc.New(workspacepg.New(pool), plans, tx, events)
	rooms := roomsvc.New(roomsvc.Deps{
		Guests: teamfake.Guests{}, Repository: roompg.New(pool), People: personsvc.New(personmem.New(), txn.Inline{}, events), Workspaces: workspaces,
		Plans: plans, Tx: tx, Events: events,
	})
	svc := contextdocsvc.New(contextdocsvc.Deps{Repository: contextdocpg.New(pool), Rooms: rooms, Workspaces: workspaces, Tx: tx, Events: events})
	tenant, ann := identity.NewTenantID(), room.Participant{User: identity.NewUserID()}
	r, err := rooms.Create(ctx, tenant, ann.User, room.Settings{Slug: "launch", Name: "Launch"})
	if err != nil {
		t.Fatal(err)
	}
	doc := contextdoc.OfRoom(tenant, r.ID)

	const writers = 8
	for base := range int64(5) {
		var wg sync.WaitGroup
		errs := make([]error, writers)
		for i := range writers {
			wg.Go(func() {
				_, errs[i] = svc.Save(ctx, doc, ann, contextdoc.SectionGoal, contextdoc.Save{Base: base, Body: fmt.Sprintf("round %d, writer %d", base, i)})
			})
		}
		wg.Wait()
		won := 0
		for _, err := range errs {
			switch {
			case err == nil:
				won++
			case !is(err, errx.TypeConflict):
				t.Fatal(err)
			}
		}
		if won != 1 {
			t.Fatalf("base %d: %d writers won", base, won)
		}
	}

	if err := rooms.Delete(ctx, tenant, ann.User, r.ID); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM context_sections) + (SELECT count(*) FROM context_versions)`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("left behind: %d %v", left, err)
	}
}
