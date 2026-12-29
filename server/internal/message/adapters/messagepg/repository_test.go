package messagepg_test

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/database/dbtest"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/message/adapters/messagepg"
	"github.com/ahoy-network/ahoy/server/internal/message/messagesvc"
	"github.com/ahoy-network/ahoy/server/internal/message/messagetest"
	"github.com/ahoy-network/ahoy/server/internal/person/adapters/personmem"
	"github.com/ahoy-network/ahoy/server/internal/person/personsvc"
	"github.com/ahoy-network/ahoy/server/internal/platform/adapters/platformoss"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/room/adapters/roompg"
	"github.com/ahoy-network/ahoy/server/internal/room/roomsvc"
	"github.com/ahoy-network/ahoy/server/internal/team/adapters/teamfake"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace/adapters/workspacemem"
	"github.com/ahoy-network/ahoy/server/internal/workspace/workspacesvc"
)

func TestPostgresRepositoryContract(t *testing.T) {
	dbtest.URL(t) // skip cleanly when AHOY_TEST_DATABASE_URL is unset
	messagetest.RunRepositoryContract(t, func(t *testing.T) (message.Repository, func(identity.TenantID, identity.RoomID)) {
		pool := dbtest.Pool(t)
		rooms := roompg.New(pool)
		return messagepg.New(pool), func(tenant identity.TenantID, id identity.RoomID) {
			r := room.New(tenant, room.Settings{Slug: "r-" + id.String()[:8], Name: "Room"}, time.Now())
			r.ID = id
			if err := rooms.Create(t.Context(), r); err != nil {
				t.Fatal(err)
			}
		}
	})
}

// TestAReaderMissesNothing writes from many sides at once while a reader
// follows by revision: it must see every message, and positions have no gaps.
func TestAReaderMissesNothing(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := t.Context()
	tx, events := database.NewRunner(pool), &eventtest.Recorder{}
	rooms := roomsvc.New(roomsvc.Deps{
		Guests: teamfake.Guests{}, Repository: roompg.New(pool), People: personsvc.New(personmem.New(), txn.Inline{}, events),
		Workspaces: workspacesvc.New(workspacemem.New(), platformoss.UnlimitedPlans{}, txn.Inline{}, events),
		Plans:      platformoss.UnlimitedPlans{}, Tx: tx, Events: events,
	})
	svc := messagesvc.New(messagesvc.Deps{Repository: messagepg.New(pool), Rooms: rooms, Tx: tx, Events: events})
	tenant, ann := identity.NewTenantID(), room.Participant{User: identity.NewUserID()}
	r, err := rooms.Create(ctx, tenant, ann.User, room.Settings{Slug: "launch", Name: "Launch"})
	if err != nil {
		t.Fatal(err)
	}

	const writers, each = 6, 15
	var wg sync.WaitGroup
	for w := range writers {
		wg.Go(func() {
			for i := range each {
				body := fmt.Sprintf("%d-%d", w, i)
				for range 2 { // a client that retries says it once
					if _, err := svc.Post(ctx, tenant, ann, r.ID, message.Post{Body: body, ClientKey: body}); err != nil {
						t.Error(err)
					}
				}
			}
		})
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()

	seen, last := map[int64]string{}, int64(0)
	for finished := false; ; {
		select {
		case <-done:
			finished = true
		default:
		}
		page, err := svc.Changes(ctx, tenant, ann, r.ID, last, 7)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range page.Items {
			seen[m.Seq] = m.Body
		}
		last = page.Rev
		if finished && !page.More {
			break
		}
	}
	if len(seen) != writers*each {
		t.Fatalf("saw %d of %d messages", len(seen), writers*each)
	}
	for seq := int64(1); seq <= writers*each; seq++ {
		if seen[seq] == "" {
			t.Fatalf("no message at position %d", seq)
		}
	}
}
