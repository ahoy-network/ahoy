// Package paneltest is the contract every panel.Repository must honour.
package paneltest

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/panel"
)

// Place is a room, and the connectors that are there.
type Place struct {
	Tenant     identity.TenantID
	Room       identity.RoomID
	Connectors []identity.NoticeSourceID
}

// RunRepositoryContract exercises a repository that newRepo makes with those
// places.
func RunRepositoryContract(t *testing.T, newRepo func(t *testing.T, places ...Place) panel.Repository) {
	ctx, at := context.Background(), time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	bookings, theirs := identity.NewNoticeSourceID(), identity.NewNoticeSourceID()
	here := Place{Tenant: identity.NewTenantID(), Room: identity.NewRoomID(), Connectors: []identity.NoticeSourceID{bookings}}
	next := Place{Tenant: here.Tenant, Room: identity.NewRoomID()}
	other := Place{Tenant: identity.NewTenantID(), Room: identity.NewRoomID(), Connectors: []identity.NoticeSourceID{theirs}}
	repo := newRepo(t, here, next, other)

	save := func(p panel.Panel, want bool) {
		t.Helper()
		if changed, err := repo.Save(ctx, p); err != nil || changed != want {
			t.Fatalf("changed %v, want %v: %v", changed, want, err)
		}
	}
	has := func(tenant identity.TenantID, in identity.RoomID, want ...panel.Panel) {
		t.Helper()
		got, err := repo.List(ctx, tenant, in)
		if err != nil || !reflect.DeepEqual(append([]panel.Panel{}, got...), append([]panel.Panel{}, want...)) {
			t.Fatalf("got %+v %v\nwant %+v", got, err, want)
		}
	}
	today := panel.Panel{Ref: panel.Ref{Source: bookings, Page: "today"}, Tenant: here.Tenant, Room: here.Room, Shown: true, UpdatedBy: identity.NewUserID(), UpdatedAt: at}
	past := today
	past.Page = "past"
	foreign := panel.Panel{Ref: panel.Ref{Source: theirs, Page: "today"}, Tenant: other.Tenant, Room: other.Room, Shown: true, UpdatedBy: identity.NewUserID(), UpdatedAt: at}

	has(here.Tenant, here.Room)
	save(today, true)
	save(past, true)
	save(foreign, true)
	has(here.Tenant, here.Room, past, today)
	has(other.Tenant, here.Room)

	// The same again changes nothing, not even who decided it.
	again := today
	again.UpdatedBy, again.UpdatedAt = identity.NewUserID(), at.Add(time.Hour)
	save(again, false)
	has(here.Tenant, here.Room, past, today)

	again.Guests = true
	save(again, true)
	has(here.Tenant, here.Room, past, again)

	// What was decided in a room says nothing in another one.
	again.Room = next.Room
	save(again, true)
	has(here.Tenant, here.Room, past)
	has(here.Tenant, next.Room, again)

	stolen := foreign
	stolen.Tenant, stolen.Room, stolen.Shown = here.Tenant, here.Room, false
	save(stolen, false)
	has(other.Tenant, other.Room, foreign)

	// Moving it forgets what was decided until then, and nothing later.
	forget := func(tenant identity.TenantID, moved time.Time) {
		t.Helper()
		if err := repo.Forget(ctx, tenant, bookings, moved); err != nil {
			t.Fatal(err)
		}
	}
	forget(other.Tenant, at.Add(2*time.Hour))
	has(here.Tenant, here.Room, past)
	forget(here.Tenant, again.UpdatedAt)
	has(here.Tenant, here.Room)
	has(here.Tenant, next.Room, again)
	has(other.Tenant, other.Room, foreign)
}
