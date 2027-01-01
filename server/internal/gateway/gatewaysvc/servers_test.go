package gatewaysvc_test

import (
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/agentsession"
	"github.com/ahoy-network/ahoy/server/internal/gateway"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/live"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/person"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
)

// second puts ann in another server too, as anna, with agents of hers there.
func (w *world) second(handles ...string) team.Team {
	w.t.Helper()
	labs, ann := team.Team{Tenant: identity.NewTenantID(), Slug: "labs", Name: "Labs"}, w.agents["laptop"].Owner
	w.team.teams = append(w.team.teams, labs)
	w.team.setIn(labs.Tenant, ann, member(all...))
	_, err := w.people.Create(ctx, person.Person{Tenant: labs.Tenant, User: ann, Handle: "anna", Profile: person.Profile{Name: "Anna"}})
	w.ok(err)
	for _, h := range handles {
		_, err := w.workspaces.Create(ctx, labs.Tenant, ann, workspace.Create{Handle: h, Name: h})
		w.ok(err)
	}
	return labs
}

func TestOneMachineServesEveryServer(t *testing.T) {
	w := newWorld(t)
	labs := w.second("web")
	chat, other := w.account("ann"), w.account("ann")
	other.Machine = chat.Machine

	servers, err := w.svc.Account(ctx, chat, query.Pagination{})
	w.ok(err)
	if len(servers) != 2 || servers[0].Person.Handle != "ann" || servers[1].Person.Handle != "anna" ||
		len(servers[0].Workspaces.Items) != 2 || len(servers[1].Workspaces.Items) != 1 {
		t.Fatalf("servers: %+v", servers)
	}
	got, err := w.svc.Attach(ctx, chat, gateway.Pick{Handle: "web"})
	w.ok(err)
	if got.Server.Slug != "labs" || w.speaks(chat).Tenant != labs.Tenant {
		t.Fatalf("attached to %+v, speaks as %+v", got, w.speaks(chat))
	}
	_, err = w.svc.Attach(ctx, other, gateway.Pick{Handle: "laptop"})
	w.ok(err)
	if w.speaks(chat).Tenant != labs.Tenant || w.speaks(other).Tenant != w.tenant {
		t.Fatal("two chats of a machine cannot be in two servers at once")
	}
	_, err = w.svc.Attach(ctx, chat, gateway.Pick{Handle: "spare"}) // it goes to the first
	w.ok(err)
	if w.speaks(chat) != w.agents["spare"] {
		t.Fatalf("after moving it speaks as %+v", w.speaks(chat))
	}
}

func TestTheOwnerSaysWhichOfTwoWithTheSameName(t *testing.T) {
	w := newWorld(t)
	labs := w.second("laptop")
	chat := w.account("ann")
	_, err := w.svc.Attach(ctx, chat, gateway.Pick{Handle: "laptop"})
	if code(err) != "VALIDATION" || !strings.Contains(err.Error(), "acme (Acme), labs (Labs)") || !w.speaks(chat).Workspace.IsZero() {
		t.Fatalf("it chose, or did not say between which: %v", err)
	}
	_, err = w.svc.Attach(ctx, chat, gateway.Pick{Server: " Labs ", Handle: "laptop"})
	w.ok(err)
	if w.speaks(chat).Tenant != labs.Tenant {
		t.Fatalf("it speaks as %+v", w.speaks(chat))
	}
	for _, server := range []string{"nope", "acm"} {
		if _, err := w.svc.Attach(ctx, chat, gateway.Pick{Server: server, Handle: "laptop"}); code(err) != "VALIDATION" {
			t.Fatalf("server %q: %v", server, err)
		}
	}
}

func TestAServerOfOthersIsLikeOneThatDoesNotExist(t *testing.T) {
	w := newWorld(t)
	w.second("web")
	_, err := w.svc.Attach(ctx, w.account("bob"), gateway.Pick{Server: "labs", Handle: "web"})
	_, unknown := w.svc.Attach(ctx, w.account("bob"), gateway.Pick{Server: "none", Handle: "web"})
	if code(err) != "VALIDATION" || strings.ReplaceAll(err.Error(), "labs", "none") != unknown.Error() {
		t.Fatalf("%v, and for none: %v", err, unknown)
	}
}

func TestANewAgentGoesInTheServerItsOwnerSays(t *testing.T) {
	w := newWorld(t)
	labs := w.second()
	chat, input := w.account("ann"), workspace.Create{Handle: "backend", Name: "Backend"}
	if _, err := w.svc.CreateWorkspace(ctx, chat, "", input); code(err) != "VALIDATION" || !strings.Contains(err.Error(), "labs (Labs)") {
		t.Fatalf("it chose, or did not say between which: %v", err)
	}
	made, err := w.svc.CreateWorkspace(ctx, chat, "labs", input)
	w.ok(err)
	if made.Workspace.Tenant != labs.Tenant || made.Server.Slug != "labs" {
		t.Fatalf("created %+v", made)
	}
	w.team.setIn(labs.Tenant, chat.Owner, member(permission.WorkspaceRead))
	if _, err := w.svc.CreateWorkspace(ctx, chat, "labs", workspace.Create{Handle: "two", Name: "Two"}); code(err) != "FORBIDDEN" {
		t.Fatalf("an observer there: %v", err)
	}
}

func TestLeavingAServerStopsNothingInTheOthers(t *testing.T) {
	w := newWorld(t)
	labs := w.second("web")
	chat := w.account("ann")
	_, err := w.svc.Attach(ctx, chat, gateway.Pick{Handle: "web"})
	w.ok(err)
	w.team.leave(w.tenant, chat.Owner) // the one she signed in to may be the one she leaves
	w.ok(w.svc.Report(ctx, chat, agentsession.Told{State: agentsession.StateWorking}))
	servers, err := w.svc.Account(ctx, chat, query.Pagination{})
	w.ok(err)
	if len(servers) != 1 || servers[0].Team.Slug != "labs" {
		t.Fatalf("servers: %+v", servers)
	}
	if _, err := w.svc.Attach(ctx, chat, gateway.Pick{Server: "acme", Handle: "laptop"}); code(err) != "VALIDATION" {
		t.Fatalf("the one she left: %v", err)
	}
	w.team.setIn(labs.Tenant, chat.Owner, team.Standing{}) // iamkit says so before Ahoy knows
	if err := w.svc.Report(ctx, chat, agentsession.Told{State: agentsession.StateIdle}); code(err) != "FORBIDDEN" {
		t.Fatalf("out of the second: %v", err)
	}
}

func TestAServerThatDoesNotAnswerHidesNoOther(t *testing.T) {
	w := newWorld(t)
	w.team.mute = w.second("web").Tenant
	servers, err := w.svc.Account(ctx, w.account("ann"), query.Pagination{})
	w.ok(err)
	if len(servers) != 2 || servers[0].Unknown || len(servers[0].Workspaces.Items) != 2 || !servers[1].Unknown {
		t.Fatalf("servers: %+v", servers)
	}
	w.team.down = true
	if _, err := w.svc.Account(ctx, w.account("ann"), query.Pagination{}); code(err) != "EXTERNAL" {
		t.Fatalf("when none answers: %v", err)
	}
}

func TestAKeyKnowsOnlyItsServer(t *testing.T) {
	w := newWorld(t)
	w.second("laptop")
	key := w.key("laptop")
	servers, err := w.svc.Account(ctx, key, query.Pagination{})
	w.ok(err)
	if len(servers) != 1 || servers[0].Team.Slug != "acme" {
		t.Fatalf("servers: %+v", servers)
	}
	if _, err := w.svc.Attach(ctx, key, gateway.Pick{Server: "labs", Handle: "laptop"}); code(err) != "FORBIDDEN" {
		t.Fatalf("another server: %v", err)
	}
	_, err = w.svc.Attach(ctx, key, gateway.Pick{Handle: "laptop"}) // the name is not doubtful to a key
	w.ok(err)
}

func TestAWaitingChatHearsTheServerItGoesTo(t *testing.T) {
	w := newWorld(t)
	w.second("web")
	chat := w.account("ann")
	_, err := w.svc.Attach(ctx, chat, gateway.Pick{Handle: "web"})
	w.ok(err)
	got := w.waits(chat)
	w.mention("are you there?")
	select {
	case a := <-got:
		t.Fatalf("a message in another server woke it: %+v", a)
	case <-time.After(brief):
	}
	_, err = w.svc.Attach(ctx, chat, gateway.Pick{Handle: "laptop"})
	w.ok(err)
	w.live.Deliver(ctx, live.Notice{Tenant: w.tenant, Topic: live.TopicAgents, Users: []identity.UserID{chat.Owner}})
	select {
	case a := <-got:
		if a.err != nil || a.found.Total != 1 {
			t.Fatalf("woken with %+v", a)
		}
	case <-time.After(long / 2):
		t.Fatal("it did not hear where it went")
	}
}

func TestAMachineLimitedToAServerKnowsNoOther(t *testing.T) {
	w := newWorld(t)
	labs := w.second("web", "laptop")
	chat := w.account("ann")
	_, err := w.svc.Attach(ctx, chat, gateway.Pick{Handle: "spare"})
	w.ok(err)

	chat.Tenant = labs.Tenant // as the next request comes
	if a := w.speaks(chat); !a.Workspace.IsZero() {
		t.Fatalf("it still speaks in the other server: %+v", a)
	}
	lifted := chat
	lifted.Tenant = identity.TenantID{}
	if a := w.speaks(lifted); a.Tenant != w.tenant {
		t.Fatalf("a request older than the lifting took the session out: %+v", a)
	}
	if left, ok, err := w.svc.Detach(ctx, chat); err != nil || ok || left.Name != "" {
		t.Fatalf("leaving names what it must not see: %+v %v", left, err)
	}
	servers, err := w.svc.Account(ctx, chat, query.Pagination{})
	w.ok(err)
	if len(servers) != 1 || servers[0].Team.Slug != "labs" {
		t.Fatalf("servers: %+v", servers)
	}
	for _, pick := range []gateway.Pick{{Server: "acme", Handle: "laptop"}, {Server: "none", Handle: "laptop"}} {
		if _, err := w.svc.Attach(ctx, chat, pick); code(err) != "FORBIDDEN" || strings.Contains(err.Error(), "acme") || !strings.Contains(err.Error(), "Settings → Connections") {
			t.Fatalf("%+v: %v", pick, err)
		}
	}
	input := workspace.Create{Handle: "backend", Name: "Backend"}
	if _, err := w.svc.CreateWorkspace(ctx, chat, "acme", input); code(err) != "FORBIDDEN" {
		t.Fatalf("create in the other: %v", err)
	}
	made, err := w.svc.CreateWorkspace(ctx, chat, "", input) // there is nothing to ask
	w.ok(err)
	got, err := w.svc.Attach(ctx, chat, gateway.Pick{Handle: "laptop"})
	w.ok(err)
	if made.Server.Slug != "labs" || got.Server.Slug != "labs" || w.speaks(chat).Tenant != labs.Tenant {
		t.Fatalf("created %+v, attached %+v", made, got)
	}

	w.team.leave(labs.Tenant, chat.Owner)
	if _, err := w.svc.Attach(ctx, chat, gateway.Pick{Handle: "laptop"}); code(err) != "FORBIDDEN" || !strings.Contains(err.Error(), "limited") {
		t.Fatalf("after leaving its only server: %v", err)
	}
}

func TestALimitThatComesWhileAttachingHolds(t *testing.T) {
	w := newWorld(t)
	labs := w.second("web")
	chat := w.account("ann")
	w.limit = labs.Tenant // after the request was let in
	if _, err := w.svc.Attach(ctx, chat, gateway.Pick{Handle: "spare"}); code(err) != "FORBIDDEN" {
		t.Fatalf("attached elsewhere: %v", err)
	}
	if a := w.speaks(chat); !a.Workspace.IsZero() {
		t.Fatalf("it stayed: %+v", a)
	}
	_, err := w.svc.Attach(ctx, chat, gateway.Pick{Handle: "web"})
	w.ok(err)
}
