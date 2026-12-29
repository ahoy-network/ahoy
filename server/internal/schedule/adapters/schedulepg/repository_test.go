package schedulepg_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/database/dbtest"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/room/adapters/roompg"
	"github.com/ahoy-network/ahoy/server/internal/schedule"
	"github.com/ahoy-network/ahoy/server/internal/schedule/adapters/schedulepg"
	"github.com/ahoy-network/ahoy/server/internal/schedule/schedulesvc"
	"github.com/ahoy-network/ahoy/server/internal/schedule/scheduletest"
	"github.com/ahoy-network/ahoy/server/internal/team"
)

func TestPostgresRepositoryContract(t *testing.T) {
	dbtest.URL(t) // skip cleanly when AHOY_TEST_DATABASE_URL is unset
	scheduletest.RunRepositoryContract(t, func(t *testing.T, rooms scheduletest.Rooms) scheduletest.Store {
		pool := dbtest.Pool(t)
		for id, tenant := range rooms {
			r := room.New(tenant, room.Settings{Slug: "r-" + id.String()[:8], Name: "Room"}, time.Now())
			r.ID = id
			if err := roompg.New(pool).Create(t.Context(), r); err != nil {
				t.Fatal(err)
			}
		}
		return schedulepg.New(pool)
	})
}

type everyone struct{ team.Places }

func (everyone) Recent(context.Context, identity.TenantID, identity.UserID) (team.Standing, error) {
	return team.Standing{Active: true, Permissions: []permission.Permission{permission.MessageSend}}, nil
}

// posts counts what is posted, without looking at the client key.
type posts struct {
	message.Commands
	mu sync.Mutex
	n  int
}

func (p *posts) Post(context.Context, identity.TenantID, room.Participant, identity.RoomID, message.Post) (message.View, error) {
	time.Sleep(10 * time.Millisecond)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.n++
	return message.View{}, nil
}

func TestSeveralReplicasSendEachOnce(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx, now := t.Context(), time.Now().UTC()
	r := room.New(identity.NewTenantID(), room.Settings{Slug: "launch", Name: "Launch"}, now)
	if err := roompg.New(pool).Create(ctx, r); err != nil {
		t.Fatal(err)
	}
	repo, said := schedulepg.New(pool), &posts{}
	const left, replicas = 20, 6
	for range left {
		if err := repo.Create(ctx, schedule.Schedule{
			ID: identity.NewScheduleID(), Tenant: r.Tenant, Room: r.ID, User: identity.NewUserID(), Body: "hi",
			When: schedule.When{Zone: "UTC", Clock: "09:00", Day: "2026-01-02"}, NextAt: now.Add(-time.Minute), CreatedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
	}
	var all sync.WaitGroup
	for range replicas {
		all.Go(func() {
			svc := schedulesvc.New(schedulesvc.Deps{Repository: repo, Finder: repo, Messages: said, Places: everyone{}, Tx: database.NewRunner(pool), Events: &eventtest.Recorder{}})
			if _, err := svc.SendDue(ctx); err != nil {
				t.Error(err)
			}
		})
	}
	all.Wait()
	due, err := repo.Due(ctx, now.Add(time.Hour), 100)
	if err != nil || len(due) != 0 || said.n != left {
		t.Fatalf("posted %d of %d, %d still due: %v", said.n, left, len(due), err)
	}
}
