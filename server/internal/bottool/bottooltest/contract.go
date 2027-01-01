// Package bottooltest holds the contract suite of bottool.Repository, run
// against every adapter.
package bottooltest

import (
	"reflect"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/bottool"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/setting"
)

// Bot is one that has to be there.
type Bot struct {
	Tenant identity.TenantID
	ID     identity.WorkspaceID
	Room   identity.RoomID // one of its team
}

// Tool returns one that asks for a key.
func Tool(tenant identity.TenantID, name, title string, at time.Time) bottool.Tool {
	return bottool.Tool{
		ID: identity.NewBotToolID(), Tenant: tenant, AddedBy: identity.NewUserID(), AddedAt: at.UTC().Truncate(time.Microsecond),
		Offer: bottool.Offer{
			Name: name, Title: title, About: "What it does.", Address: "https://example.com/mcp",
			Headers: []bottool.Header{{Name: "X-Api-Key", Value: "{key}"}},
			Asks:    []setting.Spec{{ID: "key", Name: "Key", Hint: "Ask for one.", Type: setting.Secret, Required: true}},
		},
	}
}

func is(t *testing.T, what string, err error, want errx.Type) {
	t.Helper()
	var e *errx.Error
	if !errx.As(err, &e) || e.Type != want {
		t.Fatalf("%s: want %s, got %v", what, want, err)
	}
}

// RunRepositoryContract runs the suite. open returns an empty repository where
// those bots exist.
func RunRepositoryContract(t *testing.T, open func(t *testing.T, bots ...Bot) bottool.Repository) {
	t.Helper()
	ctx, at := t.Context(), time.Now().UTC().Truncate(time.Microsecond)
	here, other := identity.NewTenantID(), identity.NewTenantID()
	helper, second := Bot{here, identity.NewWorkspaceID(), identity.NewRoomID()}, Bot{Tenant: here, ID: identity.NewWorkspaceID()}
	repo := open(t, helper, second)
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	same := func(what string, got, want any) {
		t.Helper()
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s:\n got %+v\nwant %+v", what, got, want)
		}
	}
	tools := func(tenant identity.TenantID, want ...bottool.Tool) {
		t.Helper()
		got, err := repo.Tools(ctx, tenant)
		ok(err)
		same("tools", append([]bottool.Tool{}, got...), append([]bottool.Tool{}, want...))
	}
	connections := func(b Bot, want ...bottool.Connection) {
		t.Helper()
		got, err := repo.Connections(ctx, b.Tenant, b.ID)
		ok(err)
		same("connections", append([]bottool.Connection{}, got...), append([]bottool.Connection{}, want...))
	}

	ok(repo.Lock(ctx, here))
	tools(here)
	zoo, art, foreign := Tool(here, "com.example/zoo", "Zoo", at), Tool(here, "com.example/art", "Art", at), Tool(other, "com.example/zoo", "Zoo", at)
	zoo.Reviewed, zoo.SignIn, zoo.SignInAt = true, bottool.SignInApp, "id.test"
	for _, x := range []bottool.Tool{zoo, art, foreign} {
		ok(repo.Create(ctx, x))
	}
	is(t, "the same name twice", repo.Create(ctx, Tool(here, zoo.Name, "Again", at)), errx.TypeConflict)
	tools(here, art, zoo)
	tools(other, foreign)
	app := bottool.App{Issuer: "https://id.test", ID: "id", Secret: "s"}
	is(t, "an app in another team", repo.UpdateApp(ctx, other, zoo.ID, app), errx.TypeNotFound)
	ok(repo.UpdateApp(ctx, here, zoo.ID, app))
	zoo.App = &app
	tools(here, art, zoo)

	connections(helper)
	a := bottool.Connection{Tenant: here, Bot: helper.ID, Tool: zoo.ID, Values: map[string]string{"key": "k"}, KeyBy: identity.NewUserID(), State: bottool.StateOK, Count: 3, UpdatedAt: at, Rules: bottool.Rules{Mode: bottool.ModeRead, Exceptions: map[string]bottool.Permit{"feed": bottool.PermitAsk}}, Actions: []bottool.Action{{Name: "feed", Title: "Feed", Destroys: new(bool)}}}
	b := bottool.Connection{Tenant: here, Bot: helper.ID, Tool: art.ID, Values: map[string]string{}, UpdatedAt: at, Rules: bottool.Rules{Mode: bottool.ModeAsk, Exceptions: map[string]bottool.Permit{}}, Actions: []bottool.Action{}}
	c := bottool.Connection{Tenant: here, Bot: second.ID, Tool: zoo.ID, Values: map[string]string{"key": "other"}, UpdatedAt: at, Rules: bottool.Rules{Mode: bottool.ModeFree, Exceptions: map[string]bottool.Permit{}}, Actions: []bottool.Action{}}
	for _, x := range []bottool.Connection{a, b, c} {
		ok(repo.Update(ctx, x))
	}
	connections(helper, a, b)
	connections(Bot{Tenant: other, ID: helper.ID})
	a.Values, a.State, a.Count, a.UpdatedAt = map[string]string{"key": "new"}, bottool.StateDenied, 0, at.Add(time.Hour)
	ok(repo.Update(ctx, a))
	connections(helper, a, b)
	a.Grant = &bottool.Grant{Access: "a", Refresh: "r", Token: "https://id.test/token", Resource: zoo.Address, App: app, At: at, RenewAt: at.Add(time.Hour), Doubted: true}
	ok(repo.Update(ctx, a))
	connections(helper, a, b)
	stolen := a
	stolen.Tenant, stolen.Values = other, map[string]string{"key": "stolen"}
	ok(repo.Update(ctx, stolen))
	connections(helper, a, b)

	bots, err := repo.Bots(ctx, here)
	ok(err)
	same("bots", bots, map[identity.BotToolID][]identity.WorkspaceID{zoo.ID: {helper.ID, second.ID}, art.ID: {helper.ID}})
	bots, err = repo.Bots(ctx, other)
	ok(err)
	same("bots of another team", bots, map[identity.BotToolID][]identity.WorkspaceID{})

	is(t, "remove from another team", repo.Remove(ctx, other, helper.ID, art.ID), errx.TypeNotFound)
	ok(repo.Remove(ctx, here, helper.ID, art.ID))
	is(t, "remove it again", repo.Remove(ctx, here, helper.ID, art.ID), errx.TypeNotFound)
	connections(helper, a)

	calls := func(when string, want ...bottool.Call) {
		t.Helper()
		of, err := repo.CallsOf(ctx, here, helper.ID)
		ok(err)
		same("calls of the bot "+when, of, append([]bottool.Call{}, want...))
	}
	ann, bob := identity.NewUserID(), identity.NewUserID()
	first := bottool.Call{
		ID: identity.NewBotToolCallID(), Tenant: here, Bot: helper.ID, Tool: zoo.ID, Owner: ann, Room: helper.Room, Message: identity.NewMessageID(), Thread: identity.NewMessageID(),
		Action: "feed", Arguments: []byte(`{"z":1,"a":12345678901234567890}`), State: bottool.CallAsked, CreatedAt: at,
	}
	later := first
	later.ID, later.Owner, later.Thread, later.CreatedAt = identity.NewBotToolCallID(), bob, identity.MessageID{}, at.Add(time.Minute)
	ok(repo.AddCall(ctx, later))
	ok(repo.AddCall(ctx, first))
	calls("as they came", first, later)
	hers, err := repo.CallsFor(ctx, here, ann)
	ok(err)
	same("calls for ann", hers, []bottool.Call{first})
	hers, err = repo.CallsFor(ctx, other, ann)
	ok(err)
	same("calls in another team", hers, []bottool.Call{})
	first.State, first.Reason, first.StartedAt = bottool.CallRefused, "no", at.Add(time.Hour)
	ok(repo.UpdateCall(ctx, first))
	taken := first
	taken.Tenant = other
	is(t, "change one of another team", repo.UpdateCall(ctx, taken), errx.TypeNotFound)
	is(t, "delete one of another team", repo.DeleteCall(ctx, other, first.ID), errx.TypeNotFound)
	calls("once refused", first, later)
	ok(repo.DeleteCall(ctx, here, first.ID))
	is(t, "delete it twice", repo.DeleteCall(ctx, here, first.ID), errx.TypeNotFound)
	calls("once it is over", later)
	ok(repo.Remove(ctx, here, helper.ID, zoo.ID))
	calls("without its tool")
	ok(repo.Update(ctx, a))
	ok(repo.AddCall(ctx, later))

	is(t, "delete one of another team", repo.Delete(ctx, other, zoo.ID), errx.TypeNotFound)
	ok(repo.Delete(ctx, here, zoo.ID))
	is(t, "delete it again", repo.Delete(ctx, here, zoo.ID), errx.TypeNotFound)
	tools(here, art)
	tools(other, foreign)
	connections(helper)
	connections(second)
	calls("once the tool is gone")
}
