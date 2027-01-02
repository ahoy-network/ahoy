// Package botturntest holds the contract suite of botturn.Repository, run
// against every adapter.
package botturntest

import (
	"reflect"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/botturn"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// RunRepositoryContract runs the suite. open returns an empty repository where
// those rooms of a team exist.
func RunRepositoryContract(t *testing.T, open func(t *testing.T, tenant identity.TenantID, rooms ...identity.RoomID) botturn.Repository) {
	t.Helper()
	ctx, at := t.Context(), time.Now().UTC().Truncate(time.Microsecond)
	here, other := identity.NewTenantID(), identity.NewTenantID()
	ann, bob := identity.NewUserID(), identity.NewUserID()
	bot, second := identity.NewWorkspaceID(), identity.NewWorkspaceID()
	launch, design := identity.NewRoomID(), identity.NewRoomID()
	repo := open(t, here, launch, design)
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	turns := func(tenant identity.TenantID, of identity.WorkspaceID, want ...botturn.Turn) {
		t.Helper()
		got, err := repo.Turns(ctx, tenant, of)
		ok(err)
		if !reflect.DeepEqual(append([]botturn.Turn{}, got...), append([]botturn.Turn{}, want...)) {
			t.Fatalf("turns:\n got %+v\nwant %+v", got, want)
		}
	}
	asks := func(got []botturn.Ask, err error) func(want ...botturn.Ask) {
		t.Helper()
		ok(err)
		return func(want ...botturn.Ask) {
			t.Helper()
			if !reflect.DeepEqual(append([]botturn.Ask{}, got...), append([]botturn.Ask{}, want...)) {
				t.Fatalf("asks:\n got %+v\nwant %+v", got, want)
			}
		}
	}

	ok(repo.Lock(ctx, here))
	turns(here, bot)
	one := botturn.Turn{Tenant: here, Bot: bot, Place: 1, Owner: ann, State: botturn.StateTaken, Run: "r", Minutes: 10, Until: at.Add(time.Minute), Revision: 2}
	two := botturn.Turn{Tenant: here, Bot: bot, Place: 2, Owner: bob, State: botturn.StateBot, Ended: botturn.EndGiven, Note: "Done", Revision: 4}
	ok(repo.SaveTurn(ctx, two))
	ok(repo.SaveTurn(ctx, one))
	turns(here, bot, one, two)
	turns(other, bot)
	turns(here, second)
	one.State, one.Until, one.Run, one.Ended, one.Revision = botturn.StateBot, time.Time{}, "", botturn.EndTime, 3
	ok(repo.SaveTurn(ctx, one))
	turns(here, bot, one, two)

	first := botturn.Ask{ID: identity.NewBotAskID(), Tenant: here, Bot: bot, Place: 1, Owner: ann, Room: launch, Message: identity.NewMessageID(), Text: "Sign in", CreatedAt: at}
	later := botturn.Ask{ID: identity.NewBotAskID(), Tenant: here, Bot: bot, Place: 2, Owner: bob, Room: design, Message: identity.NewMessageID(), Thread: identity.NewMessageID(), Text: "Pay", CreatedAt: at.Add(time.Second)}
	ok(repo.SaveAsk(ctx, later))
	ok(repo.SaveAsk(ctx, first))
	asks(repo.AsksOf(ctx, here, bot))(first, later)
	asks(repo.AsksOf(ctx, other, bot))()
	asks(repo.AsksFor(ctx, here, ann))(first)
	asks(repo.AsksFor(ctx, other, ann))()
	first.Answer, first.Note = botturn.AnswerDone, "It asked for a code"
	ok(repo.SaveAsk(ctx, first))
	asks(repo.AsksOf(ctx, here, bot))(first, later)

	ok(repo.DeleteAsk(ctx, other, first.ID))
	ok(repo.DeleteRoom(ctx, here, launch, second))
	ok(repo.DeleteOwner(ctx, other, ann, bot))
	asks(repo.AsksOf(ctx, here, bot))(first, later)
	ok(repo.DeleteRoom(ctx, here, design, bot))
	asks(repo.AsksOf(ctx, here, bot))(first)
	ok(repo.DeleteAsk(ctx, here, first.ID))
	asks(repo.AsksOf(ctx, here, bot))()

	ok(repo.SaveAsk(ctx, first))
	ok(repo.SaveAsk(ctx, later))
	ok(repo.DeleteOwner(ctx, here, ann, bot))
	turns(here, bot, two)
	asks(repo.AsksOf(ctx, here, bot))(later)
	ok(repo.DeleteBot(ctx, other, bot))
	turns(here, bot, two)
	ok(repo.DeleteBot(ctx, here, bot))
	turns(here, bot)
	asks(repo.AsksOf(ctx, here, bot))()
}
