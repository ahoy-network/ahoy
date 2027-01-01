package workspacesvc_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/platform"
	"github.com/ahoy-network/ahoy/server/internal/platform/adapters/platformoss"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/ahoy-network/ahoy/server/internal/workspace/adapters/workspacemem"
	"github.com/ahoy-network/ahoy/server/internal/workspace/workspacesvc"
)

type denyPlans struct{ platformoss.UnlimitedPlans }

func (denyPlans) Allow(context.Context, identity.TenantID, platform.Resource, int) error {
	return errx.Business("workspace limit reached")
}

var (
	tenant = identity.NewTenantID()
	alice  = identity.NewUserID()
	bob    = identity.NewUserID()
	ctx    = context.Background()
	clock  = func() time.Time { return time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC) }
)

func newService() (*workspacesvc.Service, *workspacemem.Repository) {
	repo := workspacemem.New()
	return workspacesvc.New(repo, platformoss.UnlimitedPlans{}, txn.Inline{}, &eventtest.Recorder{}).WithClock(clock), repo
}

func TestCreatePublishesOnlyWhenStored(t *testing.T) {
	rec := &eventtest.Recorder{}
	svc := workspacesvc.New(workspacemem.New(), platformoss.UnlimitedPlans{}, txn.Inline{}, rec).WithClock(clock)
	w, err := svc.Create(ctx, tenant, alice, workspace.Create{Handle: "main", Name: "Main"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, tenant, alice, workspace.Create{Handle: "main", Name: "Main"}); err == nil {
		t.Fatal("duplicate handle must fail")
	}
	got := rec.Events()
	if len(got) != 1 || got[0].Type != workspace.EventCreated || got[0].Subject.ID != w.ID.String() || got[0].Actor.User != alice || got[0].Tenant != tenant {
		t.Fatalf("events: %+v", got)
	}
}

func TestCreateDefaultsAndTrims(t *testing.T) {
	svc, _ := newService()
	w, err := svc.Create(ctx, tenant, alice, workspace.Create{Handle: "main", Name: "  Main  ", Description: " hi "})
	if err != nil {
		t.Fatal(err)
	}
	if w.Visibility != workspace.VisibilityTeam || w.Name != "Main" || w.Description != "hi" {
		t.Fatalf("defaults not applied: %+v", w)
	}
	if w.Tenant != tenant || w.Owner != alice || w.ID.IsZero() || !w.CreatedAt.Equal(clock()) {
		t.Fatalf("ownership/time not set: %+v", w)
	}
}

func TestCreateValidatesBeforeTouchingTheRepository(t *testing.T) {
	svc, repo := newService()
	repo.Err = errors.New("must not be reached")
	_, err := svc.Create(ctx, tenant, alice, workspace.Create{Handle: "BAD", Name: "x"})
	var ex *errx.Error
	if !errors.As(err, &ex) || ex.Type != errx.TypeValidation {
		t.Fatalf("want validation error, got %v", err)
	}
}

func TestCreateEnforcesQuota(t *testing.T) {
	repo := workspacemem.New()
	svc := workspacesvc.New(repo, denyPlans{}, txn.Inline{}, &eventtest.Recorder{})
	_, err := svc.Create(ctx, tenant, alice, workspace.Create{Handle: "main", Name: "Main"})
	var ex *errx.Error
	if !errors.As(err, &ex) || ex.Type != errx.TypeBusiness {
		t.Fatalf("want business error from the plan, got %v", err)
	}
	if page, _ := repo.List(ctx, tenant, workspace.Filter{}, query.Pagination{}); page.Page.Total != 0 {
		t.Fatal("nothing must be stored when the quota refuses")
	}
}

func TestCreateConflictOnDuplicateHandle(t *testing.T) {
	svc, _ := newService()
	in := workspace.Create{Handle: "main", Name: "Main"}
	if _, err := svc.Create(ctx, tenant, alice, in); err != nil {
		t.Fatal(err)
	}
	_, err := svc.Create(ctx, tenant, alice, in)
	var ex *errx.Error
	if !errors.As(err, &ex) || ex.Type != errx.TypeConflict {
		t.Fatalf("want conflict, got %v", err)
	}
}

func TestGetIsOwnerScoped(t *testing.T) {
	svc, _ := newService()
	w, _ := svc.Create(ctx, tenant, alice, workspace.Create{Handle: "main", Name: "Main"})
	if got, err := svc.Get(ctx, tenant, alice, w.ID); err != nil || got.ID != w.ID {
		t.Fatalf("owner must read own workspace: %v", err)
	}
	_, err := svc.Get(ctx, tenant, bob, w.ID)
	var ex *errx.Error
	if !errors.As(err, &ex) || ex.Type != errx.TypeNotFound {
		t.Fatalf("another user must get NotFound, got %v", err)
	}
}

func TestListOnlyReturnsOwnersWorkspaces(t *testing.T) {
	svc, _ := newService()
	_, _ = svc.Create(ctx, tenant, alice, workspace.Create{Handle: "a", Name: "A"})
	_, _ = svc.Create(ctx, tenant, bob, workspace.Create{Handle: "b", Name: "B"})
	page, err := svc.List(ctx, tenant, alice, query.Pagination{})
	if err != nil {
		t.Fatal(err)
	}
	if page.Page.Total != 1 || page.Items[0].Handle != "a" {
		t.Fatalf("list leaked: %+v", page)
	}
	if page.Page.Limit != query.DefaultLimit {
		t.Fatalf("pagination should be normalised, limit=%d", page.Page.Limit)
	}
}

func TestOnlyABotHasLimitsOnWhereItGoes(t *testing.T) {
	svc := workspacesvc.New(workspacemem.New(), platformoss.UnlimitedPlans{}, txn.Inline{}, &eventtest.Recorder{}).WithClock(clock)
	all, team, bogus := workspace.ReachAll, workspace.OutsideTeam, workspace.Reach("bogus")
	bot, err := svc.Create(ctx, tenant, alice, workspace.Create{Handle: "helper", Name: "Helper", Bot: true})
	if err != nil || bot.Reads != workspace.ReachHere || bot.Writes != workspace.ReachHere || bot.Outside != workspace.OutsideThread {
		t.Fatalf("it begins closed: %+v %v", bot, err)
	}
	got, err := svc.Update(ctx, tenant, alice, bot.ID, workspace.Update{Reads: &all, Outside: &team})
	if err != nil || !got.TellsDirect() || !got.TrustsOutside() || got.Writes != workspace.ReachHere {
		t.Fatalf("opened: %+v %v", got, err)
	}
	own, err := svc.Create(ctx, tenant, alice, workspace.Create{Handle: "main", Name: "Main"})
	if err != nil {
		t.Fatal(err)
	}
	for id, input := range map[identity.WorkspaceID]workspace.Update{own.ID: {Reads: &all}, bot.ID: {Writes: &bogus}} {
		var ex *errx.Error
		if _, err := svc.Update(ctx, tenant, alice, id, input); !errors.As(err, &ex) || ex.Type != errx.TypeValidation {
			t.Errorf("got %v", err)
		}
	}
}

func TestUpdateChangesOnlyWhatIsSentAndPublishesIt(t *testing.T) {
	rec := &eventtest.Recorder{}
	svc := workspacesvc.New(workspacemem.New(), platformoss.UnlimitedPlans{}, txn.Inline{}, rec).WithClock(clock)
	w, _ := svc.Create(ctx, tenant, alice, workspace.Create{Handle: "main", Name: "Main", Description: "d"})
	name, long := " New ", workspace.Visibility("bogus")
	got, err := svc.Update(ctx, tenant, alice, w.ID, workspace.Update{Name: &name})
	if err != nil || got.Name != "New" || got.Description != "d" || got.Handle != "main" {
		t.Fatalf("updated: %+v %v", got, err)
	}
	if _, err := svc.Update(ctx, tenant, alice, w.ID, workspace.Update{Name: &name}); err != nil {
		t.Fatal(err)
	}
	if n := len(rec.Events()); n != 2 || rec.Events()[1].Type != workspace.EventUpdated {
		t.Fatalf("one event per real change: %+v", rec.Events())
	}
	for what, call := range map[string]struct {
		user  identity.UserID
		input workspace.Update
		want  errx.Type
	}{
		"empty":         {alice, workspace.Update{}, errx.TypeValidation},
		"bad value":     {alice, workspace.Update{Visibility: &long}, errx.TypeValidation},
		"another owner": {bob, workspace.Update{Name: &name}, errx.TypeNotFound},
	} {
		_, err := svc.Update(ctx, tenant, call.user, w.ID, call.input)
		var ex *errx.Error
		if !errors.As(err, &ex) || ex.Type != call.want {
			t.Errorf("%s: want %s, got %v", what, call.want, err)
		}
	}
}

func TestVisibilityChangesArePublished(t *testing.T) {
	rec := &eventtest.Recorder{}
	svc := workspacesvc.New(workspacemem.New(), platformoss.UnlimitedPlans{}, txn.Inline{}, rec).WithClock(clock)
	w, err := svc.Create(ctx, tenant, alice, workspace.Create{Handle: "main", Name: "Main"})
	if err != nil {
		t.Fatal(err)
	}
	private := workspace.VisibilityPrivate
	got, err := svc.Update(ctx, tenant, alice, w.ID, workspace.Update{Visibility: &private})
	if err != nil || got.Visibility != private {
		t.Fatalf("updated: %+v %v", got, err)
	}
	if ev := rec.Events(); len(ev) != 2 || ev[1].Type != workspace.EventUpdated || ev[1].Summary == "" {
		t.Fatalf("events: %+v", ev)
	}
}

func TestDirectoryAndGetVisible(t *testing.T) {
	svc, _ := newService()
	create := func(owner identity.UserID, handle string, v workspace.Visibility) workspace.Workspace {
		w, err := svc.Create(ctx, tenant, owner, workspace.Create{Handle: handle, Name: handle, Visibility: v})
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	mine := create(alice, "mine", workspace.VisibilityPrivate)
	shared := create(bob, "shared", "")
	hidden := create(bob, "hidden", workspace.VisibilityPrivate)

	page, err := svc.Directory(ctx, tenant, alice, identity.Circle{Everyone: true}, query.Pagination{})
	if err != nil || len(page.Items) != 2 || page.Page.Limit != query.DefaultLimit {
		t.Fatalf("directory: %+v %v", page, err)
	}
	for _, w := range page.Items {
		if w.ID == hidden.ID {
			t.Fatalf("a private workspace of someone else is listed: %+v", w)
		}
	}
	if got, err := svc.GetVisible(ctx, tenant, shared.ID); err != nil || got.ID != shared.ID {
		t.Fatalf("visible: %+v %v", got, err)
	}
	for what, id := range map[string]identity.WorkspaceID{"private": hidden.ID, "own private": mine.ID, "unknown": identity.NewWorkspaceID()} {
		var ex *errx.Error
		if _, err := svc.GetVisible(ctx, tenant, id); !errors.As(err, &ex) || ex.Type != errx.TypeNotFound {
			t.Errorf("%s: want NotFound, got %v", what, err)
		}
	}
}

func TestDeleteFreesTheHandleAndPublishesOnce(t *testing.T) {
	rec := &eventtest.Recorder{}
	svc := workspacesvc.New(workspacemem.New(), platformoss.UnlimitedPlans{}, txn.Inline{}, rec).WithClock(clock)
	w, _ := svc.Create(ctx, tenant, alice, workspace.Create{Handle: "main", Name: "Main"})
	if err := svc.Delete(ctx, tenant, bob, w.ID); !isType(err, errx.TypeNotFound) {
		t.Fatalf("another owner: want NotFound, got %v", err)
	}
	if err := svc.Delete(ctx, tenant, alice, w.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(ctx, tenant, alice, w.ID); !isType(err, errx.TypeNotFound) {
		t.Fatalf("again: want NotFound, got %v", err)
	}
	got := rec.Events()
	if len(got) != 2 || got[1].Type != workspace.EventDeleted || got[1].Subject.ID != w.ID.String() || got[1].Actor.User != alice || !got[1].OccurredAt.Equal(clock()) {
		t.Fatalf("events: %+v", got)
	}
	if _, err := svc.Get(ctx, tenant, alice, w.ID); !isType(err, errx.TypeNotFound) {
		t.Fatalf("get: want NotFound, got %v", err)
	}
	named, err := svc.GetMany(ctx, tenant, []identity.WorkspaceID{w.ID})
	if err != nil || len(named) != 1 || !named[0].Deleted() || named[0].Name != "Main" {
		t.Fatalf("still named: %+v %v", named, err)
	}
	if _, err := svc.Create(ctx, tenant, alice, workspace.Create{Handle: "main", Name: "Next"}); err != nil {
		t.Fatalf("the handle is free again: %v", err)
	}
}

func isType(err error, want errx.Type) bool {
	var ex *errx.Error
	return errors.As(err, &ex) && ex.Type == want
}
