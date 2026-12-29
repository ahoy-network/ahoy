package contextdocsvc_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/contextdoc"
	"github.com/ahoy-network/ahoy/server/internal/contextdoc/adapters/contextdocmem"
	"github.com/ahoy-network/ahoy/server/internal/contextdoc/contextdocsvc"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/person"
	"github.com/ahoy-network/ahoy/server/internal/person/adapters/personmem"
	"github.com/ahoy-network/ahoy/server/internal/person/personsvc"
	"github.com/ahoy-network/ahoy/server/internal/platform/adapters/platformoss"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/room/adapters/roommem"
	"github.com/ahoy-network/ahoy/server/internal/room/roomsvc"
	"github.com/ahoy-network/ahoy/server/internal/team/adapters/teamfake"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/ahoy-network/ahoy/server/internal/workspace/adapters/workspacemem"
	"github.com/ahoy-network/ahoy/server/internal/workspace/workspacesvc"
)

var ctx = context.Background()

const (
	goal    = contextdoc.SectionGoal
	public  = contextdoc.SectionPublic
	private = contextdoc.SectionPrivate
)

// world is a private room owned by ann, with bob as member, eve as observer
// and laptop, ann's agent. spare is another agent of ann's, in no room. dan is
// in the team, outside the room.
type world struct {
	t      *testing.T
	svc    *contextdocsvc.Service
	rooms  *roomsvc.Service
	agents *workspacesvc.Service
	events *eventtest.Recorder // of the context only
	tenant identity.TenantID
	room   contextdoc.Doc
	laptop contextdoc.Doc
	who    map[string]room.Participant
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, events: &eventtest.Recorder{}, tenant: identity.NewTenantID(), who: map[string]room.Participant{}}
	people := personmem.New()
	for _, h := range []string{"ann", "bob", "eve", "dan"} {
		w.who[h] = room.Participant{User: identity.NewUserID()}
		_, err := people.Create(ctx, person.Person{Tenant: w.tenant, User: w.who[h].User, Handle: h, Profile: person.Profile{Name: "Name " + h}})
		w.ok(err)
	}
	quiet, plans := &eventtest.Recorder{}, platformoss.UnlimitedPlans{}
	workspaces := workspacesvc.New(workspacemem.New(), plans, txn.Inline{}, quiet)
	w.agents = workspaces
	w.rooms = roomsvc.New(roomsvc.Deps{
		Guests: teamfake.Guests{}, Repository: roommem.New(), People: personsvc.New(people, txn.Inline{}, quiet), Workspaces: workspaces,
		Plans: plans, Tx: txn.Inline{}, Events: quiet,
	})
	ann := w.who["ann"].User
	r, err := w.rooms.Create(ctx, w.tenant, ann, room.Settings{Slug: "launch", Name: "Launch"})
	w.ok(err)
	w.room = contextdoc.OfRoom(w.tenant, r.ID)
	for h, role := range map[string]room.Role{"bob": room.RoleMember, "eve": room.RoleObserver} {
		_, err := w.rooms.AddPerson(ctx, w.tenant, ann, r.ID, room.AddPerson{User: w.who[h].User, Role: role})
		w.ok(err)
	}
	for _, h := range []string{"laptop", "spare"} {
		x, err := workspaces.Create(ctx, w.tenant, ann, workspace.Create{Handle: h, Name: "Agent " + h})
		w.ok(err)
		w.who[h] = room.Participant{User: ann, Workspace: x.ID}
	}
	_, err = w.rooms.AddAgent(ctx, w.tenant, ann, r.ID, room.AddAgent{Workspace: w.who["laptop"].Workspace})
	w.ok(err)
	w.laptop = contextdoc.OfWorkspace(w.tenant, w.who["laptop"].Workspace)
	w.svc = contextdocsvc.New(contextdocsvc.Deps{
		Repository: contextdocmem.New(), Rooms: w.rooms, Workspaces: workspaces, Tx: txn.Inline{}, Events: w.events,
	})
	return w
}

func (w *world) ok(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) save(doc contextdoc.Doc, who string, section contextdoc.Section, base int64, body string) contextdoc.View {
	w.t.Helper()
	saved, err := w.svc.Save(ctx, doc, w.who[who], section, contextdoc.Save{Base: base, Body: body})
	w.ok(err)
	if saved.Proposal != nil {
		w.t.Fatalf("nobody has to approve this: %+v", saved.Proposal)
	}
	return saved.View
}

func code(err error) string {
	var ex *errx.Error
	if errors.As(err, &ex) {
		return ex.Code
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

const (
	notFound  = "NOT_FOUND"
	forbidden = "FORBIDDEN"
	conflict  = "CONFLICT"
	invalid   = "VALIDATION"
)

func TestSaveCompareAndRevert(t *testing.T) {
	w := newWorld(t)
	first := w.save(w.room, "ann", goal, 0, "  ship it\r\nsoon \n")
	if first.Number != 1 || first.Body != "ship it\nsoon" || first.By.Handle != "ann" || first.Author.Tenant != w.tenant {
		t.Fatalf("first: %+v", first)
	}
	second := w.save(w.room, "laptop", goal, 1, "ship it today")
	if second.Number != 2 || second.By.Handle != "ann/laptop" {
		t.Fatalf("second: %+v", second)
	}

	back, err := w.svc.Revert(ctx, w.room, w.who["bob"], goal, contextdoc.Revert{Base: 2, Version: 1})
	w.ok(err)
	if back.Number != 3 || back.Body != first.Body || back.RevertedFrom != 1 || back.By.Handle != "bob" {
		t.Fatalf("reverted: %+v", back)
	}
	old, err := w.svc.Version(ctx, w.room, w.who["eve"], goal, 2)
	w.ok(err)
	if old.Body != "ship it today" {
		t.Fatalf("nothing is lost: %+v", old)
	}
	page, err := w.svc.Versions(ctx, w.room, w.who["eve"], goal, query.Pagination{})
	w.ok(err)
	if len(page.Items) != 3 || page.Items[0].Number != 3 || page.Items[1].By.Handle != "ann/laptop" || page.Items[1].Body != "" {
		t.Fatalf("history: %+v", page.Items)
	}
	if got := w.events.Types(); len(got) != 3 {
		t.Fatalf("events: %v", got)
	}
	last := w.events.Events()[2]
	if last.Actor.User != w.who["bob"].User || !strings.Contains(last.Summary, "version 1") {
		t.Fatalf("event: %+v", last)
	}
	for _, e := range w.events.Events() {
		if strings.Contains(e.Summary+string(e.Payload), "ship it") {
			t.Fatalf("an event carries the text: %+v", e)
		}
	}

	_, err = w.svc.Revert(ctx, w.room, w.who["bob"], goal, contextdoc.Revert{Base: 3, Version: 9})
	if code(err) != notFound {
		t.Fatalf("a version that does not exist: %v", err)
	}
}

func TestTwoEditsOfTheSameBase(t *testing.T) {
	w := newWorld(t)
	w.save(w.room, "ann", goal, 0, "one")
	w.save(w.room, "ann", goal, 1, "two")

	_, err := w.svc.Save(ctx, w.room, w.who["bob"], goal, contextdoc.Save{Base: 1, Body: "mine"})
	var ex *errx.Error
	if code(err) != conflict || !errors.As(err, &ex) || ex.Details["version"] != int64(2) {
		t.Fatalf("a conflict tells the current version: %v", err)
	}
	if _, err = w.svc.Revert(ctx, w.room, w.who["bob"], goal, contextdoc.Revert{Base: 1, Version: 1}); code(err) != conflict {
		t.Fatalf("reverting on an old base: %v", err)
	}
	if _, err = w.svc.Save(ctx, w.room, w.who["bob"], goal, contextdoc.Save{Base: 7, Body: "mine"}); code(err) != conflict {
		t.Fatalf("a base from the future: %v", err)
	}
	if v := w.save(w.room, "bob", contextdoc.SectionStatus, 0, "mine"); v.Number != 1 {
		t.Fatalf("sections do not collide: %+v", v)
	}

	before := len(w.events.Events())
	if v := w.save(w.room, "ann", goal, 1, "two"); v.Number != 2 || v.By.Handle != "ann" {
		t.Fatalf("a repeated save returns what it made: %+v", v)
	}
	if v := w.save(w.room, "ann", contextdoc.SectionLinks, 0, " "); v.Number != 0 {
		t.Fatalf("nothing to write: %+v", v)
	}
	if got := len(w.events.Events()); got != before {
		t.Fatalf("no change, no event: %d", got-before)
	}
	if v := w.save(w.room, "ann", goal, 2, ""); v.Number != 3 || v.Body != "" {
		t.Fatalf("a section can be emptied: %+v", v)
	}
}

func TestWhoMayDoWhat(t *testing.T) {
	w := newWorld(t)
	dm, err := w.rooms.OpenDM(ctx, w.tenant, w.who["ann"].User, room.OpenDM{User: w.who["bob"].User})
	w.ok(err)
	direct := contextdoc.OfRoom(w.tenant, dm.ID)
	for _, doc := range []contextdoc.Doc{w.room, w.laptop} {
		for _, section := range doc.Sections() {
			w.save(doc, "ann", section, 0, "text")
		}
	}
	spare := contextdoc.OfWorkspace(w.tenant, w.who["spare"].Workspace)
	foreign, foreignRoom := w.laptop, w.room
	foreign.Tenant, foreignRoom.Tenant = identity.NewTenantID(), identity.NewTenantID()

	all, card, none := w.room.Sections(), []contextdoc.Section{public}, []contextdoc.Section(nil)
	both := w.laptop.Sections()
	for name, tc := range map[string]struct {
		doc   contextdoc.Doc
		who   string
		reads []contextdoc.Section
		edits bool
	}{
		"room, owner":                       {w.room, "ann", all, true},
		"room, member":                      {w.room, "bob", all, true},
		"room, agent":                       {w.room, "laptop", all, true},
		"room, observer":                    {w.room, "eve", all, false},
		"room, outsider":                    {w.room, "dan", none, false},
		"room, agent outside":               {w.room, "spare", none, false},
		"room, other tenant":                {foreignRoom, "ann", none, false},
		"direct message":                    {direct, "ann", none, false},
		"agent, its owner":                  {w.laptop, "ann", both, true},
		"agent, itself":                     {w.laptop, "laptop", both, true},
		"agent, another of its owner":       {w.laptop, "spare", card, false},
		"agent, someone in a room with it":  {w.laptop, "bob", card, false},
		"agent, someone who has not met it": {w.laptop, "dan", none, false},
		"agent in no room, someone else":    {spare, "bob", none, false},
		"agent, other tenant":               {foreign, "ann", none, false},
		"no such agent":                     {contextdoc.OfWorkspace(w.tenant, identity.NewWorkspaceID()), "ann", none, false},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := w.svc.Get(ctx, tc.doc, w.who[tc.who])
			if len(tc.reads) == 0 {
				if code(err) != notFound {
					t.Fatalf("read: %+v %v", got, err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			var sections []contextdoc.Section
			for _, v := range got.Sections {
				sections = append(sections, v.Section)
			}
			if !reflect.DeepEqual(sections, tc.reads) || slices.Contains(got.Actions, contextdoc.ActionEdit) != tc.edits {
				t.Errorf("sees %v, may %v", sections, got.Actions)
			}
			for _, section := range append(tc.doc.Sections(), "nope") {
				readable, want := (contextdoc.Access{Readable: tc.reads}).Reads(section), notFound
				if readable {
					want = ""
				}
				if _, err := w.svc.Version(ctx, tc.doc, w.who[tc.who], section, 1); code(err) != want {
					t.Errorf("version of %s: %v", section, err)
				}
				if _, err := w.svc.Versions(ctx, tc.doc, w.who[tc.who], section, query.Pagination{}); code(err) != want {
					t.Errorf("history of %s: %v", section, err)
				}
				if readable && !tc.edits {
					want = forbidden
				}
				if _, err := w.svc.Save(ctx, tc.doc, w.who[tc.who], section, contextdoc.Save{Base: 1, Body: "text"}); code(err) != want {
					t.Errorf("save %s: %v", section, err)
				}
				if _, err := w.svc.Revert(ctx, tc.doc, w.who[tc.who], section, contextdoc.Revert{Base: 1, Version: 1}); code(err) != want {
					t.Errorf("revert %s: %v", section, err)
				}
			}
		})
	}
}

func TestGetShowsWhatIsNotWritten(t *testing.T) {
	w := newWorld(t)
	w.save(w.laptop, "ann", private, 0, "secret")
	got, err := w.svc.Get(ctx, w.laptop, w.who["ann"])
	w.ok(err)
	if got.Agent != (room.Named{Handle: "ann/laptop", Name: "Agent laptop"}) {
		t.Errorf("agent: %+v", got.Agent)
	}
	if s := got.Sections; s[0].Number != 0 || s[0].By != (room.Named{}) || s[1].Number != 1 || s[1].Body != "secret" {
		t.Errorf("sections: %+v", s)
	}
	e := w.events.Events()[0]
	if e.Subject.Kind != "workspace" || !strings.Contains(string(e.Payload), w.who["ann"].User.String()) {
		t.Errorf("the owner has to hear it: %+v", e)
	}
}

func TestInputIsChecked(t *testing.T) {
	w := newWorld(t)
	for name, in := range map[string]contextdoc.Save{
		"base": {Base: -1}, "long": {Body: strings.Repeat("ñ", contextdoc.MaxBodyLen+1)}, "null": {Body: "a\x00b"},
	} {
		if _, err := w.svc.Save(ctx, w.room, w.who["ann"], goal, in); code(err) != invalid {
			t.Errorf("%s: %v", name, err)
		}
	}
	w.save(w.room, "ann", goal, 0, strings.Repeat("ñ", contextdoc.MaxBodyLen))
	for name, in := range map[string]contextdoc.Revert{"base": {Base: -1, Version: 1}, "version": {Base: 1}} {
		if _, err := w.svc.Revert(ctx, w.room, w.who["ann"], goal, in); code(err) != invalid {
			t.Errorf("%s: %v", name, err)
		}
	}
}
