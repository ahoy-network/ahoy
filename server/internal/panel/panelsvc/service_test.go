package panelsvc_test

import (
	"context"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/botpack"
	"github.com/ahoy-network/ahoy/server/internal/botpack/botpacktest"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/panel"
	"github.com/ahoy-network/ahoy/server/internal/panel/adapters/panelmem"
	"github.com/ahoy-network/ahoy/server/internal/panel/panelsvc"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/txn"
)

var ctx = context.Background()

// world is a room of ann, with bob and the guest gus, and a connector in it.
type world struct {
	t              *testing.T
	svc            *panelsvc.Service
	events         *eventtest.Recorder
	apps           *botpacktest.Connectors
	tenant         identity.TenantID
	in             room.Room
	ann, bob, gus  identity.UserID
	roles          map[identity.UserID]room.Role
	away           map[identity.UserID]bool
	bookings, bare identity.NoticeSourceID
}

type rooms struct {
	room.Queries
	w *world
}

func (r rooms) Access(_ context.Context, tenant identity.TenantID, who room.Participant, id identity.RoomID) (room.Access, error) {
	role, ok := r.w.roles[who.User]
	if tenant != r.w.tenant || id != r.w.in.ID {
		return room.Access{}, errx.NotFound("room not found")
	}
	if !ok {
		return room.Access{}, errx.Forbidden("you are not in this room")
	}
	return room.Access{Room: r.w.in, Member: room.Member{Kind: room.KindPerson, User: who.User, Role: role}}, nil
}

func (r rooms) Names(_ context.Context, _ identity.TenantID, who []room.Participant) (map[room.Participant]room.Named, error) {
	return map[room.Participant]room.Named{who[0]: {Name: "Ann"}}, nil
}

type packages struct {
	botpack.Queries
	w *world
}

func (p packages) Of(_ context.Context, _ identity.TenantID, id identity.ProgramID) (botpack.Setup, error) {
	if id != identity.ProgramOf(p.w.bookings) {
		return botpack.Setup{}, errx.NotFound("it has no package")
	}
	return botpack.Setup{Manifest: botpack.Manifest{Kind: botpack.KindConnector, Pages: []botpack.Page{
		{ID: "today", Name: "Today", Access: botpack.AccessChannel},
		{ID: "admin", Name: "Admin", Access: botpack.AccessOwner},
	}}}, nil
}

type people struct {
	team.Places
	w *world
}

func (p people) Recent(_ context.Context, _ identity.TenantID, user identity.UserID) (team.Standing, error) {
	may := []permission.Permission{permission.RoomRead, permission.TeamRead}
	if user == p.w.gus {
		may = may[:1]
	}
	return team.Standing{Active: !p.w.away[user], Permissions: may}, nil
}

func (p people) IsGuest(_ context.Context, _ identity.TenantID, user identity.UserID) (bool, error) {
	return user == p.w.gus, nil
}

func (p people) Guests(context.Context, identity.TenantID) ([]identity.UserID, error) {
	return []identity.UserID{p.w.gus}, nil
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{
		t: t, events: &eventtest.Recorder{}, tenant: identity.NewTenantID(), ann: identity.NewUserID(), bob: identity.NewUserID(), gus: identity.NewUserID(),
		bookings: identity.NewNoticeSourceID(), bare: identity.NewNoticeSourceID(), away: map[identity.UserID]bool{},
	}
	w.roles = map[identity.UserID]room.Role{w.ann: room.RoleOwner, w.bob: room.RoleMember, w.gus: room.RoleMember}
	w.in = room.Room{ID: identity.NewRoomID(), Tenant: w.tenant, Kind: room.KindRoom, Settings: room.Settings{Slug: "sales"}}
	w.apps = &botpacktest.Connectors{All: []notice.Source{
		{ID: w.bookings, Tenant: w.tenant, Room: w.in.ID, Kind: notice.KindApp, Name: "Bookings"},
		{ID: w.bare, Tenant: w.tenant, Room: w.in.ID, Kind: notice.KindApp, Name: "Outside"},
	}}
	site, err := botpack.NewSite("https://*.bots.test")
	if err != nil {
		t.Fatal(err)
	}
	w.svc = w.on(site)
	return w
}

func (w *world) on(site botpack.Site) *panelsvc.Service {
	return panelsvc.New(panelsvc.Deps{
		Repository: panelmem.New(), Rooms: rooms{w: w}, Guests: people{w: w}, Places: people{w: w}, Connectors: w.apps, Packages: packages{w: w}, Site: site, Tx: txn.Inline{}, Events: w.events,
	})
}

func (w *world) today() panel.Ref { return panel.Ref{Source: w.bookings, Page: "today"} }

func (w *world) set(shown, guests bool) {
	w.t.Helper()
	if v, err := w.svc.Set(ctx, w.tenant, w.ann, w.in.ID, panel.Set{Ref: w.today(), Shown: shown, Guests: guests}); err != nil || v.Shown != shown || v.Guests != guests || v.Name != "Today" {
		w.t.Fatalf("%+v %v", v, err)
	}
}

// finds is how many panels someone gets, and whether they get in the one there is.
func (w *world) finds(user identity.UserID) (int, bool) {
	w.t.Helper()
	all, err := w.svc.List(ctx, w.tenant, user, w.in.ID)
	if err != nil {
		w.t.Fatal(err)
	}
	_, err = w.svc.See(ctx, w.tenant, user, w.in.ID, w.today())
	if err != nil && code(err) != "NOT_FOUND" {
		w.t.Fatal(err)
	}
	return len(all), err == nil
}

func code(err error) string {
	var e *errx.Error
	if errx.As(err, &e) {
		return e.Code
	}
	return ""
}

func TestWhoManagesTheRoomDecidesWhoSeesAPanel(t *testing.T) {
	w := newWorld(t)
	want := func(name string, user identity.UserID, listed int, in bool) {
		t.Helper()
		if n, got := w.finds(user); n != listed || got != in {
			t.Errorf("%s: listed %d, in %v", name, n, got)
		}
	}
	// Nobody decided yet: only who may show it knows of it.
	want("ann", w.ann, 1, false)
	want("bob", w.bob, 0, false)

	w.set(true, false)
	want("ann", w.ann, 1, true)
	want("bob", w.bob, 1, true)
	want("gus", w.gus, 0, false)

	w.set(true, true)
	want("gus", w.gus, 1, true)
	if v, err := w.svc.See(ctx, w.tenant, w.gus, w.in.ID, w.today()); err != nil || !v.Guest || v.Role != room.RoleMember || v.Slug != "sales" || v.Name != "Ann" {
		t.Errorf("%+v %v", v, err)
	}

	w.set(true, true)
	if n := len(w.events.Events()); n != 2 {
		t.Errorf("deciding the same again was told: %d", n)
	}
	w.set(false, true)
	want("bob", w.bob, 0, false)
	want("gus", w.gus, 0, false)
}

func TestLeavingCountsAtOnce(t *testing.T) {
	w := newWorld(t)
	w.set(true, true)
	sees := func(user identity.UserID, in identity.RoomID) string {
		_, err := w.svc.See(ctx, w.tenant, user, in, w.today())
		return code(err)
	}
	if got := sees(w.bob, w.in.ID); got != "" {
		t.Fatal(got)
	}
	w.away[w.bob] = true
	if got := sees(w.bob, w.in.ID); got != "NOT_FOUND" {
		t.Errorf("out of the server: %s", got)
	}
	delete(w.away, w.bob)
	delete(w.roles, w.bob)
	if got := sees(w.bob, w.in.ID); got != "NOT_FOUND" {
		t.Errorf("out of the room: %s", got)
	}
	if got := sees(w.ann, identity.NewRoomID()); got != "NOT_FOUND" {
		t.Errorf("another room: %s", got)
	}
	// A connector that is moved takes no panel along, and leaves none.
	w.apps.All[0].Room = identity.NewRoomID()
	if got := sees(w.ann, w.in.ID); got != "NOT_FOUND" {
		t.Errorf("the connector went away: %s", got)
	}
	if on, err := w.svc.Shown(ctx, w.tenant, w.today()); err != nil || on {
		t.Errorf("shown where nobody decided: %v %v", on, err)
	}
	// Nor does it find what was decided there when it comes back.
	if err := w.svc.Forget(ctx, w.tenant, w.bookings, time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	w.apps.All[0].Room = w.in.ID
	if got := sees(w.ann, w.in.ID); got != "NOT_FOUND" {
		t.Errorf("it came back: %s", got)
	}
}

func TestOnlyADeclaredPanelIsShown(t *testing.T) {
	w := newWorld(t)
	for name, c := range map[string]struct {
		user identity.UserID
		ref  panel.Ref
		want string
	}{
		"a member":            {w.bob, w.today(), "FORBIDDEN"},
		"a guest":             {w.gus, w.today(), "FORBIDDEN"},
		"someone outside":     {identity.NewUserID(), w.today(), "FORBIDDEN"},
		"a page of the owner": {w.ann, panel.Ref{Source: w.bookings, Page: "admin"}, "NOT_FOUND"},
		"one without code":    {w.ann, panel.Ref{Source: w.bare, Page: "today"}, "NOT_FOUND"},
		"another connector":   {w.ann, panel.Ref{Source: identity.NewNoticeSourceID(), Page: "today"}, "NOT_FOUND"},
	} {
		if _, err := w.svc.Set(ctx, w.tenant, c.user, w.in.ID, panel.Set{Ref: c.ref, Shown: true}); code(err) != c.want {
			t.Errorf("%s: %v", name, err)
		}
	}
	if on, err := w.svc.Shown(ctx, w.tenant, w.today()); err != nil || on {
		t.Errorf("shown: %v %v", on, err)
	}
	if all, err := w.on(botpack.Site{}).List(ctx, w.tenant, w.ann, w.in.ID); err != nil || len(all) != 0 {
		t.Errorf("a server without a place for pages: %v %v", all, err)
	}
}
