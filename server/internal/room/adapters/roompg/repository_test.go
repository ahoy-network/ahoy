package roompg_test

import (
	"errors"
	"sync"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/database/dbtest"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/person"
	"github.com/ahoy-network/ahoy/server/internal/person/adapters/personmem"
	"github.com/ahoy-network/ahoy/server/internal/person/personsvc"
	"github.com/ahoy-network/ahoy/server/internal/platform/adapters/platformoss"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/room/adapters/roompg"
	"github.com/ahoy-network/ahoy/server/internal/room/roomsvc"
	"github.com/ahoy-network/ahoy/server/internal/room/roomtest"
	"github.com/ahoy-network/ahoy/server/internal/team/adapters/teamfake"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace/adapters/workspacemem"
	"github.com/ahoy-network/ahoy/server/internal/workspace/workspacesvc"
)

func TestPostgresRepositoryContract(t *testing.T) {
	dbtest.URL(t) // skip cleanly when AHOY_TEST_DATABASE_URL is unset
	roomtest.RunRepositoryContract(t, func(t *testing.T) room.Repository { return roompg.New(dbtest.Pool(t)) })
}

// together runs every call at once and returns their errors.
func together(calls ...func() error) []error {
	errs := make([]error, len(calls))
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i, call := range calls {
		wg.Go(func() {
			<-start
			errs[i] = call()
		})
	}
	close(start)
	wg.Wait()
	return errs
}

// TestConcurrentChanges races commands over the same room on real locks. An
// error may be a refusal, never an internal failure such as a deadlock.
func TestConcurrentChanges(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := t.Context()
	tenant := identity.NewTenantID()
	people := personmem.New()
	var users []identity.UserID
	for _, h := range []string{"ann", "bob", "cat"} {
		p := person.Person{Tenant: tenant, User: identity.NewUserID(), Handle: h}
		if _, err := people.Create(ctx, p); err != nil {
			t.Fatal(err)
		}
		users = append(users, p.User)
	}
	ann, bob, cat := users[0], users[1], users[2]
	events := &eventtest.Recorder{}
	repo := roompg.New(pool)
	svc := roomsvc.New(roomsvc.Deps{
		Guests: teamfake.Guests{}, Repository: repo, People: personsvc.New(people, txn.Inline{}, events),
		Workspaces: workspacesvc.New(workspacemem.New(), platformoss.UnlimitedPlans{}, txn.Inline{}, events),
		Plans:      platformoss.UnlimitedPlans{}, Tx: database.NewRunner(pool), Events: events,
	})
	refusals := func(t *testing.T, errs []error) (n int) {
		t.Helper()
		for _, err := range errs {
			if err == nil {
				continue
			}
			var ex *errx.Error
			if !errors.As(err, &ex) || ex.Type == errx.TypeInternal {
				t.Fatalf("unexpected failure: %v", err)
			}
			n++
		}
		return n
	}
	newRoom := func(t *testing.T, slug string) room.View {
		t.Helper()
		v, err := svc.Create(ctx, tenant, ann, room.Settings{Slug: slug, Name: slug, Visibility: room.VisibilityTeam, JoinPolicy: room.JoinOpen})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}

	t.Run("joining twice at once adds one member", func(t *testing.T) {
		v := newRoom(t, "join")
		join := func() error { _, err := svc.Join(ctx, tenant, bob, v.ID); return err }
		if n := refusals(t, together(join, join, join, join)); n != 0 {
			t.Fatalf("join is a no-op for a member, %d refused", n)
		}
		if got, err := svc.Get(ctx, tenant, bob, v.ID); err != nil || got.People != 2 {
			t.Fatalf("people: %+v %v", got, err)
		}
	})

	t.Run("two transfers at once leave one owner", func(t *testing.T) {
		v := newRoom(t, "transfer")
		var to []identity.MemberID
		for _, u := range []identity.UserID{bob, cat} {
			if _, err := svc.Join(ctx, tenant, u, v.ID); err != nil {
				t.Fatal(err)
			}
			m, err := repo.FindPerson(ctx, tenant, v.ID, u)
			if err != nil {
				t.Fatal(err)
			}
			to = append(to, m.ID)
		}
		errs := together(
			func() error { _, err := svc.Transfer(ctx, tenant, ann, v.ID, to[0]); return err },
			func() error { _, err := svc.Transfer(ctx, tenant, ann, v.ID, to[1]); return err },
		)
		if n := refusals(t, errs); n != 1 {
			t.Fatalf("exactly one transfer must win, %d refused", n)
		}
	})

	t.Run("the last use of a link", func(t *testing.T) {
		v := newRoom(t, "link")
		inv, err := svc.InviteByLink(ctx, tenant, ann, v.ID, room.InviteByLink{MaxUses: 1})
		if err != nil {
			t.Fatal(err)
		}
		errs := together(
			func() error { _, err := svc.Redeem(ctx, tenant, bob, inv.Token); return err },
			func() error { _, err := svc.Redeem(ctx, tenant, bob, inv.Token); return err },
			func() error { _, err := svc.Redeem(ctx, tenant, cat, inv.Token); return err },
		)
		if n := refusals(t, errs); n != 1 && n != 2 {
			t.Fatalf("only one person must enter, %d refused", n)
		}
		if got, err := svc.Get(ctx, tenant, ann, v.ID); err != nil || got.People != 2 {
			t.Fatalf("people: %+v %v", got, err)
		}
	})

	t.Run("the next owner leaving during a transfer", func(t *testing.T) {
		v := newRoom(t, "leave")
		if _, err := svc.Join(ctx, tenant, bob, v.ID); err != nil {
			t.Fatal(err)
		}
		m, err := repo.FindPerson(ctx, tenant, v.ID, bob)
		if err != nil {
			t.Fatal(err)
		}
		errs := together(
			func() error { _, err := svc.Transfer(ctx, tenant, ann, v.ID, m.ID); return err },
			func() error { return svc.Leave(ctx, tenant, bob, v.ID) },
		)
		if n := refusals(t, errs); n != 1 {
			t.Fatalf("exactly one must win, %d refused", n)
		}
		members, err := repo.Members(ctx, tenant, v.ID, query.Pagination{})
		if err != nil || len(members.Items) == 0 || members.Items[0].Role != room.RoleOwner {
			t.Fatalf("the room lost its owner: %+v %v", members, err)
		}
	})
}
