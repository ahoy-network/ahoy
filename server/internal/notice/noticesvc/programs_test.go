package noticesvc_test

import (
	"context"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/notice/noticesvc"
	"github.com/ahoy-network/ahoy/server/internal/txn"
)

func TestAnAppHasOneKeyAtATime(t *testing.T) {
	w := newWorld(t)
	made, err := w.svc.Create(ctx, w.tenant, w.ann, w.room, notice.Create{Name: "Bookings", Kind: notice.KindApp})
	w.ok(err)
	works := func(key string) bool {
		_, err := w.svc.Authenticate(ctx, key)
		return err == nil
	}
	first, err := w.svc.Rekey(ctx, w.tenant, made.Source.ID)
	w.ok(err)
	if works(made.Secret) || !works(first.Secret) {
		t.Error("only the new one works")
	}
	second, err := w.svc.Rekey(ctx, w.tenant, made.Source.ID)
	w.ok(err)
	of := func(x notice.Issued) identity.WorkspaceKeyID {
		id, err := notice.KeyOf(x.Source.Hash)
		w.ok(err)
		return id
	}
	w.ok(w.svc.Unkey(ctx, w.tenant, made.Source.ID, of(first)))
	if !works(second.Secret) {
		t.Error("taking back a former key took the one it has")
	}
	w.ok(w.svc.Unkey(ctx, w.tenant, made.Source.ID, of(second)))
	if works(second.Secret) {
		t.Error("it still works")
	}
	w.ok(w.svc.Unkey(ctx, w.tenant, identity.NewNoticeSourceID(), of(second)))
}

// moving loses the first lock, as when the app is moved right before it.
type moving struct {
	notice.Repository
	lost bool
}

func (m *moving) Lock(ctx context.Context, tenant identity.TenantID, in identity.RoomID, id identity.NoticeSourceID) (notice.Source, error) {
	if !m.lost {
		m.lost = true
		return notice.Source{}, errx.NotFound("notice source not found")
	}
	return m.Repository.Lock(ctx, tenant, in, id)
}

func TestAKeyIsTakenBackWhileTheAppMoves(t *testing.T) {
	w := newWorld(t)
	made, err := w.svc.Create(ctx, w.tenant, w.ann, w.room, notice.Create{Name: "Bookings", Kind: notice.KindApp})
	w.ok(err)
	key, err := notice.KeyOf(made.Source.Hash)
	w.ok(err)
	svc := noticesvc.New(noticesvc.Deps{Repository: &moving{Repository: w.repo}, Tx: txn.Inline{}, Events: w.events})
	w.ok(svc.Unkey(ctx, w.tenant, made.Source.ID, key))
	if _, err := w.svc.Authenticate(ctx, made.Secret); err == nil {
		t.Error("it still works")
	}
}

func TestOnlyAnAppHasCode(t *testing.T) {
	w := newWorld(t)
	w.places.admin = w.ann
	app, hook := w.app("Bookings"), w.source("Sentry").Source
	if _, err := w.svc.Rekey(ctx, w.tenant, hook.ID); code(err) != "NOT_FOUND" {
		t.Errorf("a key: %v", err)
	}
	if _, err := w.svc.Administered(ctx, w.tenant, w.ann, hook.ID); code(err) != "NOT_FOUND" {
		t.Errorf("a hook: %v", err)
	}
	apps, err := w.svc.Apps(ctx, w.tenant, []identity.NoticeSourceID{hook.ID, app.ID})
	w.ok(err)
	if len(apps) != 1 || apps[0].ID != app.ID {
		t.Errorf("got %+v", apps)
	}
}

func TestTheCodeOfAnAppIsForAdministrators(t *testing.T) {
	w := newWorld(t)
	app := w.app("Bookings")
	if _, err := w.svc.Administered(ctx, w.tenant, w.ann, app.ID); code(err) != "NOT_FOUND" {
		t.Errorf("a member: %v", err)
	}
	w.places.admin = w.ann
	got, err := w.svc.Administered(ctx, w.tenant, w.ann, app.ID)
	w.ok(err)
	if got.ID != app.ID {
		t.Errorf("got %+v", got)
	}
	w.places.away[w.ann] = true
	if _, err := w.svc.Administered(ctx, w.tenant, w.ann, app.ID); code(err) != "NOT_FOUND" {
		t.Errorf("who left: %v", err)
	}
}
