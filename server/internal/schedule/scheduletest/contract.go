// Package scheduletest is the contract every schedule.Repository must honour.
package scheduletest

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/schedule"
)

// Rooms are the ones the messages are for, and whose they are.
type Rooms map[identity.RoomID]identity.TenantID

// Store is what an adapter offers.
type Store interface {
	schedule.Repository
	schedule.Finder
}

// RunRepositoryContract exercises a Store that newRepo makes with those rooms.
func RunRepositoryContract(t *testing.T, newRepo func(t *testing.T, rooms Rooms) Store) {
	ctx, at := context.Background(), time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	tenant, other, in, there := identity.NewTenantID(), identity.NewTenantID(), identity.NewRoomID(), identity.NewRoomID()
	ann, bob := identity.NewUserID(), identity.NewUserID()
	repo := newRepo(t, Rooms{in: tenant, there: other})
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	add := func(tn identity.TenantID, room identity.RoomID, user identity.UserID, minutes int, when schedule.When) schedule.Schedule {
		t.Helper()
		s := schedule.Schedule{
			ID: identity.NewScheduleID(), Tenant: tn, Room: room, User: user, Body: "hi", When: when,
			NextAt: at.Add(time.Duration(minutes) * time.Minute), CreatedAt: at,
		}
		ok(repo.Create(ctx, s))
		return s
	}
	weekly := schedule.When{Zone: "America/Lima", Clock: "09:30", Days: []time.Weekday{time.Monday, time.Sunday}}
	once := schedule.When{Zone: "Europe/Madrid", Clock: "10:00", Day: "2026-01-31"}
	late, soon := add(tenant, in, ann, 10, weekly), add(tenant, in, ann, 5, once)
	bobs, theirs := add(tenant, in, bob, 1, once), add(other, there, ann, 2, once)

	for _, want := range []schedule.Schedule{late, soon} {
		got, err := repo.Lock(ctx, tenant, want.ID)
		ok(err)
		if !got.NextAt.Equal(want.NextAt) || !reflect.DeepEqual(got.When, want.When) || got.Body != "hi" || got.User != ann || got.Room != in {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	}
	var ex *errx.Error
	if _, err := repo.Lock(ctx, other, late.ID); !errx.As(err, &ex) || ex.Type != errx.TypeNotFound {
		t.Fatalf("another tenant: %v", err)
	}
	page, err := repo.List(ctx, tenant, in, ann, query.Pagination{})
	ok(err)
	if page.Page.Total != 2 || len(page.Items) != 2 || page.Items[0].ID != soon.ID || page.Items[1].ID != late.ID {
		t.Fatalf("the next one first, and only one's own: %+v", page)
	}

	due := func(minutes, limit int, want ...schedule.Schedule) {
		t.Helper()
		got, err := repo.Due(ctx, at.Add(time.Duration(minutes)*time.Minute), limit)
		ok(err)
		ids := []schedule.Due{}
		for _, s := range want {
			ids = append(ids, schedule.Due{Tenant: s.Tenant, ID: s.ID})
		}
		if !reflect.DeepEqual(append([]schedule.Due{}, got...), ids) {
			t.Fatalf("after %d minutes: got %v, want %v", minutes, got, ids)
		}
	}
	due(0, 10)
	due(5, 10, bobs, theirs, soon)
	due(5, 1, bobs)
	until := at.Add(8 * time.Minute)
	bobs.ClaimedUntil = &until
	ok(repo.Update(ctx, bobs))
	due(5, 10, theirs, soon)
	due(8, 10, theirs, soon, bobs) // the one that failed goes behind
	theirs.StoppedAt = &at
	ok(repo.Update(ctx, theirs))
	soon.NextAt = at.Add(time.Hour)
	ok(repo.Update(ctx, soon))
	due(8, 10, bobs)
	ok(repo.Delete(ctx, other, bobs.ID))
	due(8, 10, bobs)
	ok(repo.Delete(ctx, tenant, bobs.ID))
	due(8, 10)
}
