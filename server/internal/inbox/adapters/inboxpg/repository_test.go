package inboxpg_test

import (
	"sync"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/database/dbtest"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/inbox"
	"github.com/ahoy-network/ahoy/server/internal/inbox/adapters/inboxpg"
	"github.com/ahoy-network/ahoy/server/internal/inbox/inboxsvc"
	"github.com/ahoy-network/ahoy/server/internal/inbox/inboxtest"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/message/adapters/messagepg"
	"github.com/ahoy-network/ahoy/server/internal/message/messagesvc"
	"github.com/ahoy-network/ahoy/server/internal/person/adapters/personmem"
	"github.com/ahoy-network/ahoy/server/internal/person/personsvc"
	"github.com/ahoy-network/ahoy/server/internal/platform/adapters/platformoss"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/room/adapters/roompg"
	"github.com/ahoy-network/ahoy/server/internal/room/roomsvc"
	"github.com/ahoy-network/ahoy/server/internal/team/adapters/teamfake"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/ahoy-network/ahoy/server/internal/workspace/adapters/workspacepg"
	"github.com/ahoy-network/ahoy/server/internal/workspace/workspacesvc"
)

func TestPostgresRepositoryContract(t *testing.T) {
	dbtest.URL(t) // skip cleanly when AHOY_TEST_DATABASE_URL is unset
	inboxtest.RunRepositoryContract(t, func(t *testing.T) (inbox.Repository, func(identity.TenantID, identity.RoomID) identity.MessageID) {
		pool := dbtest.Pool(t)
		rooms, messages, seq := roompg.New(pool), messagepg.New(pool), map[identity.RoomID]int64{}
		return inboxpg.New(pool), func(tenant identity.TenantID, in identity.RoomID) identity.MessageID {
			if seq[in] == 0 {
				r := room.New(tenant, room.Settings{Slug: "r-" + in.String()[:8], Name: "Room"}, time.Now())
				r.ID = in
				if err := rooms.Create(t.Context(), r); err != nil {
					t.Fatal(err)
				}
				if _, err := messages.Lock(t.Context(), tenant, in); err != nil {
					t.Fatal(err)
				}
			}
			seq[in]++
			m := message.Message{
				ID: identity.NewMessageID(), Tenant: tenant, Room: in, Seq: seq[in], Rev: seq[in], Body: "hi",
				Author: message.Author{Tenant: tenant, Participant: room.Participant{User: identity.NewUserID()}}, CreatedAt: time.Now(),
			}
			if err := messages.Add(t.Context(), m); err != nil {
				t.Fatal(err)
			}
			return m.ID
		}
	})
}

// TestNothingIsLeftBehind delivers a message, twice, while it is deleted or its
// agent leaves: whoever gets there first, no item may remain.
func TestNothingIsLeftBehind(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := t.Context()
	tx, events, plans := database.NewRunner(pool), &eventtest.Recorder{}, platformoss.UnlimitedPlans{}
	workspaces := workspacesvc.New(workspacepg.New(pool), plans, tx, events)
	rooms := roomsvc.New(roomsvc.Deps{
		Guests: teamfake.Guests{}, Repository: roompg.New(pool), People: personsvc.New(personmem.New(), txn.Inline{}, events), Workspaces: workspaces,
		Plans: plans, Tx: tx, Events: events,
	})
	messages := messagesvc.New(messagesvc.Deps{Repository: messagepg.New(pool), Rooms: rooms, Tx: tx, Events: events})
	repo := inboxpg.New(pool)
	svc := inboxsvc.New(inboxsvc.Deps{Repository: repo, Messages: messages, Rooms: rooms, Workspaces: workspaces, Tx: tx, Events: events})

	tenant, ann := identity.NewTenantID(), room.Participant{User: identity.NewUserID()}
	always := room.Settings{Slug: "launch", Name: "Launch", WakeMode: room.WakeAlways}
	r, err := rooms.Create(ctx, tenant, ann.User, always)
	if err != nil {
		t.Fatal(err)
	}
	bot, err := workspaces.Create(ctx, tenant, ann.User, workspace.Create{Handle: "laptop", Name: "Laptop"})
	if err != nil {
		t.Fatal(err)
	}
	for round := range 20 {
		member, err := rooms.AddAgent(ctx, tenant, ann.User, r.ID, room.AddAgent{Workspace: bot.ID})
		if err != nil {
			t.Fatal(err)
		}
		m, err := messages.Post(ctx, tenant, ann, r.ID, message.Post{Body: "hello"})
		if err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		run := func(steps ...func() error) {
			wg.Go(func() {
				for _, step := range steps {
					if err := step(); err != nil {
						t.Error(err)
					}
				}
			})
		}
		receive := func() error { return svc.Receive(ctx, tenant, m.ID) }
		run(receive)
		run(receive)
		leave := []func() error{
			func() error { return rooms.RemoveMember(ctx, tenant, ann.User, r.ID, member.ID) },
			func() error { return svc.Leave(ctx, tenant, r.ID, bot.ID) },
		}
		if round%2 == 0 {
			run(
				func() error { return messages.Delete(ctx, tenant, ann, r.ID, m.ID) },
				func() error { return svc.Withdraw(ctx, tenant, r.ID, m.ID) },
			)
		} else {
			run(leave...)
		}
		wg.Wait()
		left, err := repo.List(ctx, tenant, ann.User, []identity.RoomID{r.ID}, inbox.Filter{}, query.Pagination{})
		if err != nil || len(left.Items) != 0 {
			t.Fatalf("round %d: left behind %+v %v", round, left.Items, err)
		}
		if round%2 == 0 {
			for _, step := range leave {
				if err := step(); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}
