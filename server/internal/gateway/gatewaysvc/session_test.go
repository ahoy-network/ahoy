package gatewaysvc_test

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/gateway"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/machine"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey"
)

// owners maps a person to an agent of theirs.
var owners = map[string]string{"ann": "laptop", "bob": "server"}

// account opens a chat with the account of a person.
func (w *world) account(who string) gateway.Connection {
	c := gateway.WithAccount(machine.Access{Machine: identity.NewMachineID(), Name: "desk", User: w.agents[owners[who]].Owner})
	c.Session, c.Tool = identity.NewAgentSessionID(), "test-client"
	return c
}

// key opens a session with a new key of an agent.
func (w *world) key(agent string) gateway.Connection {
	a := w.agents[agent]
	c := gateway.WithKey(workspacekey.Access{Key: identity.NewWorkspaceKeyID(), Name: agent + " key", Tenant: w.tenant, Workspace: a.Workspace, Owner: a.Owner})
	c.Session, c.Tool = identity.NewAgentSessionID(), "test-client"
	return c
}

// speaks returns the agent a session speaks as, or the zero one.
func (w *world) speaks(c gateway.Connection) gateway.Agent {
	w.t.Helper()
	a, ok, err := w.svc.Speaker(ctx, c)
	w.ok(err)
	if ok == a.Workspace.IsZero() {
		w.t.Fatalf("speaker: %+v %v", a, ok)
	}
	return a
}

func TestAnAccountSpeaksAsTheWorkspaceItAttachesTo(t *testing.T) {
	w := newWorld(t)
	chat := w.account("ann")
	w.ok(w.svc.Open(ctx, chat))
	if a := w.speaks(chat); !a.Workspace.IsZero() {
		t.Fatalf("it speaks as %+v without being told", a)
	}
	got, err := w.svc.Attach(ctx, chat, gateway.Pick{Handle: " Laptop "})
	w.ok(err)
	if got.Workspace.Handle != "laptop" || got.Replaced || w.speaks(chat) != w.agents["laptop"] {
		t.Fatalf("attached to %+v, speaks as %+v", got, w.speaks(chat))
	}
	_, err = w.svc.Attach(ctx, chat, gateway.Pick{Handle: "spare"})
	w.ok(err)
	if w.speaks(chat) != w.agents["spare"] {
		t.Fatalf("after moving it speaks as %+v", w.speaks(chat))
	}
	left, was, err := w.svc.Detach(ctx, chat)
	w.ok(err)
	if !was || left.Handle != "spare" || !w.speaks(chat).Workspace.IsZero() {
		t.Fatalf("left %+v %v", left, was)
	}
	if _, was, err := w.svc.Detach(ctx, chat); was || err != nil {
		t.Fatalf("leaving twice: %v %v", was, err)
	}
	w.ok(w.svc.Close(ctx, chat))
}

func TestAWorkspaceOfSomeoneElseIsLikeOneThatDoesNotExist(t *testing.T) {
	w := newWorld(t)
	chat := w.account("ann")
	for _, handle := range []string{"server", "nope"} {
		if _, err := w.svc.Attach(ctx, chat, gateway.Pick{Handle: handle}); code(err) != "VALIDATION" {
			t.Fatalf("%s: %v", handle, err)
		}
	}
}

func TestAKeyTakesItsWorkspaceAndNoOther(t *testing.T) {
	w := newWorld(t)
	first, second := w.key("laptop"), w.key("laptop")
	w.ok(w.svc.Open(ctx, first))
	if w.speaks(first) != w.agents["laptop"] {
		t.Fatalf("it speaks as %+v", w.speaks(first))
	}
	if _, err := w.svc.Attach(ctx, first, gateway.Pick{Handle: "spare"}); code(err) != "FORBIDDEN" {
		t.Fatalf("another workspace of the same owner: %v", err)
	}
	w.ok(w.svc.Open(ctx, second))
	if !w.speaks(first).Workspace.IsZero() || w.speaks(second) != w.agents["laptop"] {
		t.Fatal("the new session did not take the place of the first")
	}
	got, err := w.svc.Attach(ctx, first, gateway.Pick{Handle: "laptop"})
	w.ok(err)
	if !got.Replaced || !w.speaks(second).Workspace.IsZero() {
		t.Fatal("the first could not come back when asked")
	}
	who, err := w.svc.Account(ctx, first, query.Pagination{})
	w.ok(err)
	if len(who) != 1 || len(who[0].Workspaces.Items) != 1 || who[0].Workspaces.Items[0].Handle != "laptop" {
		t.Fatalf("a key lists %+v", who)
	}
}

func TestWhoLeftTheTeamAttachesNothing(t *testing.T) {
	w := newWorld(t)
	chat, key := w.account("ann"), w.key("laptop")
	w.team.set(chat.Owner, team.Standing{Permissions: all})
	if _, err := w.svc.Attach(ctx, chat, gateway.Pick{Handle: "laptop"}); code(err) != "FORBIDDEN" {
		t.Fatalf("attach: %v", err)
	}
	if err := w.svc.Open(ctx, key); code(err) != "FORBIDDEN" {
		t.Fatalf("open: %v", err)
	}
}

func TestAnAccountCreatesAWorkspaceAndTakesItWhenAsked(t *testing.T) {
	w := newWorld(t)
	chat := w.account("ann")
	created, err := w.svc.CreateWorkspace(ctx, chat, "", workspace.Create{Handle: " Backend ", Name: "Backend"})
	w.ok(err)
	made := created.Workspace
	if created.Server.Slug != "acme" || made.Handle != "backend" || made.Owner != chat.Owner || made.Tenant != w.tenant || !w.speaks(chat).Workspace.IsZero() {
		t.Fatalf("created %+v, speaks as %+v", made, w.speaks(chat))
	}
	_, err = w.svc.Attach(ctx, chat, gateway.Pick{Handle: "backend"})
	w.ok(err)
	if w.speaks(chat).Workspace != made.ID {
		t.Fatalf("it speaks as %+v", w.speaks(chat))
	}
	if _, err := w.svc.CreateWorkspace(ctx, chat, "", workspace.Create{Handle: "backend", Name: "Again"}); code(err) != "CONFLICT" {
		t.Fatalf("the same handle: %v", err)
	}
	if _, err := w.svc.CreateWorkspace(ctx, chat, "", workspace.Create{Handle: "no spaces", Name: "X"}); code(err) != "VALIDATION" {
		t.Fatalf("a bad handle: %v", err)
	}
}

func TestWhoMayNotCreateAWorkspace(t *testing.T) {
	w := newWorld(t)
	input := workspace.Create{Handle: "backend", Name: "Backend"}
	if _, err := w.svc.CreateWorkspace(ctx, w.key("laptop"), "", input); code(err) != "FORBIDDEN" {
		t.Fatalf("a key: %v", err)
	}
	chat := w.account("ann")
	w.team.set(chat.Owner, member(permission.WorkspaceRead))
	if _, err := w.svc.CreateWorkspace(ctx, chat, "", input); code(err) != "FORBIDDEN" {
		t.Fatalf("an observer: %v", err)
	}
	w.team.set(chat.Owner, team.Standing{Permissions: all})
	if _, err := w.svc.CreateWorkspace(ctx, chat, "", input); code(err) != "FORBIDDEN" {
		t.Fatalf("someone who left: %v", err)
	}
}
