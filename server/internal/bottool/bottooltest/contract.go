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
	helper, second := Bot{here, identity.NewWorkspaceID()}, Bot{here, identity.NewWorkspaceID()}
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
	a := bottool.Connection{Tenant: here, Bot: helper.ID, Tool: zoo.ID, Values: map[string]string{"key": "k"}, KeyBy: identity.NewUserID(), State: bottool.StateOK, Count: 3, UpdatedAt: at}
	b := bottool.Connection{Tenant: here, Bot: helper.ID, Tool: art.ID, Values: map[string]string{}, UpdatedAt: at}
	c := bottool.Connection{Tenant: here, Bot: second.ID, Tool: zoo.ID, Values: map[string]string{"key": "other"}, UpdatedAt: at}
	for _, x := range []bottool.Connection{a, b, c} {
		ok(repo.Update(ctx, x))
	}
	connections(helper, a, b)
	connections(Bot{other, helper.ID})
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

	is(t, "delete one of another team", repo.Delete(ctx, other, zoo.ID), errx.TypeNotFound)
	ok(repo.Delete(ctx, here, zoo.ID))
	is(t, "delete it again", repo.Delete(ctx, here, zoo.ID), errx.TypeNotFound)
	tools(here, art)
	tools(other, foreign)
	connections(helper)
	connections(second)
}
