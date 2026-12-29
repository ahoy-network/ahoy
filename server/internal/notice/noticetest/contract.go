// Package noticetest is the contract every notice.Repository must honour.
package noticetest

import (
	"context"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/query"
)

// Rooms are the ones the sources are for, and whose they are.
type Rooms map[identity.RoomID]identity.TenantID

// RunRepositoryContract exercises a notice.Repository that newRepo makes with
// those rooms.
func RunRepositoryContract(t *testing.T, newRepo func(t *testing.T, rooms Rooms) notice.Repository) {
	ctx, at := context.Background(), time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	tenant, other, in, second := identity.NewTenantID(), identity.NewTenantID(), identity.NewRoomID(), identity.NewRoomID()
	repo := newRepo(t, Rooms{in: tenant, second: tenant})
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	missing := func(err error) {
		t.Helper()
		var ex *errx.Error
		if !errx.As(err, &ex) || ex.Type != errx.TypeNotFound {
			t.Fatalf("got %v, want not found", err)
		}
	}
	add := func(name string, room identity.RoomID, minutes int) notice.Source {
		t.Helper()
		s := notice.Source{
			ID: identity.NewNoticeSourceID(), Tenant: tenant, Room: room, Name: name, Hint: "abcd", Hash: notice.HashOf(name),
			CreatedBy: identity.NewUserID(), CreatedAt: at.Add(time.Duration(minutes) * time.Minute),
		}
		ok(repo.Create(ctx, s))
		return s
	}
	sentry, grafana := add("Sentry", in, 0), add("Grafana", in, 1)
	add("Elsewhere", second, 2)

	got, err := repo.FindByHash(ctx, tenant, sentry.Hash)
	ok(err)
	if got.ID != sentry.ID || got.Name != "Sentry" || got.Room != in || got.CreatedBy != sentry.CreatedBy || !got.CreatedAt.Equal(at) || got.LastUsedAt != nil {
		t.Fatalf("got %+v", got)
	}
	_, err = repo.FindByHash(ctx, other, sentry.Hash)
	missing(err)
	_, err = repo.FindByHash(ctx, tenant, notice.HashOf("nobody"))
	missing(err)
	_, err = repo.Lock(ctx, tenant, second, sentry.ID)
	missing(err)
	_, err = repo.Lock(ctx, other, in, sentry.ID)
	missing(err)
	_, err = repo.Lock(ctx, tenant, in, sentry.ID)
	ok(err)

	for i, use := range []struct {
		after time.Duration
		want  int
	}{{0, 1}, {50 * time.Second, 2}, {55 * time.Second, 1}, {56 * time.Second, 2}, {time.Hour, 1}} {
		n, err := repo.Use(ctx, tenant, sentry.ID, at.Add(use.after))
		if err != nil || n != use.want {
			t.Fatalf("use %d: got %d %v, want %d", i, n, err, use.want)
		}
	}
	_, err = repo.Use(ctx, other, sentry.ID, at)
	missing(err)

	page, err := repo.List(ctx, tenant, in, query.Pagination{})
	ok(err)
	if page.Page.Total != 2 || len(page.Items) != 2 || page.Items[0].ID != grafana.ID || page.Items[1].LastUsedAt == nil {
		t.Fatalf("got %+v", page)
	}
	page, err = repo.List(ctx, tenant, in, query.Pagination{Limit: 1, Offset: 1})
	ok(err)
	if page.Page.Total != 2 || len(page.Items) != 1 || page.Items[0].ID != sentry.ID {
		t.Fatalf("second page: %+v", page)
	}
	page, err = repo.List(ctx, other, in, query.Pagination{})
	if err != nil || len(page.Items) != 0 {
		t.Fatalf("another tenant: %+v %v", page, err)
	}

	ok(repo.Delete(ctx, other, sentry.ID))
	_, err = repo.FindByHash(ctx, tenant, sentry.Hash)
	ok(err)
	ok(repo.Delete(ctx, tenant, sentry.ID))
	_, err = repo.FindByHash(ctx, tenant, sentry.Hash)
	missing(err)
}
