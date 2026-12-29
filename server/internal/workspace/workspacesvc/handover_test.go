package workspacesvc_test

import (
	"errors"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/platform/adapters/platformoss"
	"github.com/ahoy-network/ahoy/server/internal/team/adapters/teamfake"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/ahoy-network/ahoy/server/internal/workspace/adapters/workspacemem"
	"github.com/ahoy-network/ahoy/server/internal/workspace/workspacesvc"
)

type handing struct {
	svc   *workspacesvc.Service
	team  *teamfake.Directory
	rec   *eventtest.Recorder
	carol identity.UserID
	bot   workspace.Workspace
}

// newHanding has a bot of alice, with alice, bob and carol in the team.
func newHanding(t *testing.T) handing {
	t.Helper()
	h := handing{carol: identity.NewUserID(), rec: &eventtest.Recorder{}}
	h.team = teamfake.New(alice, bob, h.carol)
	h.svc = workspacesvc.New(workspacemem.New(), platformoss.UnlimitedPlans{}, txn.Inline{}, h.rec).WithClock(clock).WithTeam(h.team)
	var err error
	if h.bot, err = h.svc.Create(ctx, tenant, alice, workspace.Create{Handle: "helper", Name: "Helper", Bot: true}); err != nil {
		t.Fatal(err)
	}
	return h
}

func TestAGuestHandsOverNothing(t *testing.T) {
	h := newHanding(t)
	h.team.Give(alice, permission.RoleGuest)
	if err := h.svc.HandOver(ctx, tenant, alice, h.bot.ID, bob); !isType(err, errx.TypeAuthorization) {
		t.Fatalf("a guest's: %v", err)
	}
	if got, err := h.svc.Get(ctx, tenant, alice, h.bot.ID); err != nil || got.Owner != alice {
		t.Fatalf("it is still theirs: %+v %v", got, err)
	}
}

func TestHandOverGivesTheBotAndPublishesOnce(t *testing.T) {
	h := newHanding(t)
	if err := h.svc.HandOver(ctx, tenant, alice, h.bot.ID, bob); err != nil {
		t.Fatal(err)
	}
	got, err := h.svc.Get(ctx, tenant, bob, h.bot.ID)
	if err != nil || got.Owner != bob || !got.Bot || got.OwnerAway {
		t.Fatalf("bob has it: %+v %v", got, err)
	}
	if _, err := h.svc.Get(ctx, tenant, alice, h.bot.ID); !isType(err, errx.TypeNotFound) {
		t.Fatalf("alice does not: %v", err)
	}
	events := h.rec.Events()
	last := events[len(events)-1]
	if len(events) != 2 || last.Type != workspace.EventHandedOver || last.Actor.User != alice || last.Subject.ID != h.bot.ID.String() {
		t.Fatalf("events: %+v", events)
	}
	if err := h.svc.HandOver(ctx, tenant, alice, h.bot.ID, bob); !isType(err, errx.TypeNotFound) {
		t.Fatalf("again, as the one who no longer owns it: want NotFound, got %v", err)
	}
	if len(h.rec.Events()) != 2 {
		t.Fatal("repeating it published again")
	}
}

func TestHandOverRefuses(t *testing.T) {
	h := newHanding(t)
	plain, _ := h.svc.Create(ctx, tenant, alice, workspace.Create{Handle: "plain", Name: "Plain"})
	_, _ = h.svc.Create(ctx, tenant, bob, workspace.Create{Handle: "helper", Name: "Bob's"})
	outsider := identity.NewUserID()
	h.team.Fail(errors.New("iamkit is down"))
	down := h.svc.HandOver(ctx, tenant, alice, h.bot.ID, bob)
	h.team.Fail(nil)

	for name, tc := range map[string]struct {
		err  error
		want errx.Type
	}{
		"not a bot":              {h.svc.HandOver(ctx, tenant, alice, plain.ID, bob), errx.TypeBusiness},
		"to oneself":             {h.svc.HandOver(ctx, tenant, alice, h.bot.ID, alice), errx.TypeValidation},
		"to nobody":              {h.svc.HandOver(ctx, tenant, alice, h.bot.ID, identity.UserID{}), errx.TypeValidation},
		"someone outside":        {h.svc.HandOver(ctx, tenant, alice, h.bot.ID, outsider), errx.TypeValidation},
		"the same handle":        {h.svc.HandOver(ctx, tenant, alice, h.bot.ID, bob), errx.TypeConflict},
		"not the owner":          {h.svc.HandOver(ctx, tenant, bob, h.bot.ID, h.carol), errx.TypeNotFound},
		"another team":           {h.svc.HandOver(ctx, identity.NewTenantID(), alice, h.bot.ID, bob), errx.TypeNotFound},
		"the team does not know": {down, ""},
	} {
		if tc.want == "" {
			if down == nil || isType(down, errx.TypeValidation) {
				t.Errorf("%s: want the error as it is, got %v", name, down)
			}
			continue
		}
		if !isType(tc.err, tc.want) {
			t.Errorf("%s: want %s, got %v", name, tc.want, tc.err)
		}
	}
	if got, _ := h.svc.Get(ctx, tenant, alice, h.bot.ID); got.Owner != alice || len(h.rec.Events()) != 3 {
		t.Fatalf("nothing changed: %+v, %d events", got, len(h.rec.Events()))
	}
}

func TestOwnerlessBotsAreForAnAdministrator(t *testing.T) {
	h := newHanding(t)
	_, _ = h.svc.Create(ctx, tenant, bob, workspace.Create{Handle: "kept", Name: "Kept", Bot: true})
	_, _ = h.svc.Create(ctx, tenant, alice, workspace.Create{Handle: "plain", Name: "Plain"})
	if got, err := h.svc.Ownerless(ctx, tenant, bob); err != nil || len(got) != 0 {
		t.Fatalf("while alice is in: %+v %v", got, err)
	}
	if err := h.svc.HandOverOwnerless(ctx, tenant, bob, h.bot.ID, h.carol); !isType(err, errx.TypeNotFound) {
		t.Fatalf("the owner is still in: want NotFound, got %v", err)
	}

	h.team.Remove(alice)
	got, err := h.svc.Ownerless(ctx, tenant, bob)
	if err != nil || len(got) != 1 || got[0].ID != h.bot.ID {
		t.Fatalf("only the bot of the one who left: %+v %v", got, err)
	}
	if _, err := h.svc.Ownerless(ctx, tenant, alice); !isType(err, errx.TypeAuthorization) {
		t.Fatalf("an administrator who left: want Forbidden, got %v", err)
	}
	if err := h.svc.HandOverOwnerless(ctx, tenant, alice, h.bot.ID, h.carol); !isType(err, errx.TypeAuthorization) {
		t.Fatalf("an administrator who left: want Forbidden, got %v", err)
	}
	if err := h.svc.HandOverOwnerless(ctx, tenant, bob, h.bot.ID, alice); !isType(err, errx.TypeValidation) {
		t.Fatalf("to someone who left: want Validation, got %v", err)
	}
	if err := h.svc.HandOverOwnerless(ctx, tenant, bob, h.bot.ID, h.carol); err != nil {
		t.Fatal(err)
	}
	moved, err := h.svc.Get(ctx, tenant, h.carol, h.bot.ID)
	if err != nil || moved.Owner != h.carol {
		t.Fatalf("carol has it: %+v %v", moved, err)
	}
	events := h.rec.Events()
	if last := events[len(events)-1]; last.Type != workspace.EventHandedOver || last.Actor.User != bob {
		t.Fatalf("the administrator did it: %+v", last)
	}
	if got, _ := h.svc.Ownerless(ctx, tenant, bob); len(got) != 0 {
		t.Fatalf("it has someone in charge: %+v", got)
	}
}
