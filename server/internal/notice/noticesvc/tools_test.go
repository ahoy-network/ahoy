package noticesvc_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
)

// agent is a bot of someone in the room.
func (w *world) agent(owner identity.UserID, handle string) room.Participant {
	w.t.Helper()
	x, err := w.workspaces.Create(ctx, w.tenant, owner, workspace.Create{Handle: handle, Name: handle, Bot: true})
	w.ok(err)
	_, err = w.rooms.AddAgent(ctx, w.tenant, owner, w.room, room.AddAgent{Workspace: x.ID})
	w.ok(err)
	return room.Participant{User: owner, Workspace: x.ID}
}

func (w *world) link(app notice.Source, agent room.Participant, grants notice.Grants) {
	w.t.Helper()
	w.ok(w.svc.LinkAgent(ctx, w.tenant, agent.User, w.room, app.ID, agent.Workspace, grants))
}

func (w *world) offered(agent room.Participant, messages ...identity.MessageID) string {
	w.t.Helper()
	got, err := w.svc.Offered(ctx, w.tenant, agent, messages, false)
	w.ok(err)
	names := make([]string, len(got))
	for i, o := range got {
		names[i] = o.Name
	}
	slices.Sort(names)
	return strings.Join(names, " ")
}

var booking = notice.Tools{
	{Name: "cancel_mine", Description: "Cancel a booking of theirs", For: notice.ForCustomer, Input: json.RawMessage(`{"properties":{"hour":{"type":"string"}}}`)},
	{Name: "list_all", Description: "Every booking of the day"},
}

// scene is a WhatsApp with Ana and Luis, and an app of bookings for a bot.
type scene struct {
	*world
	whatsapp, bookings notice.Source
	bot                room.Participant
	ana, luis          message.View
}

func newScene(t *testing.T, grants notice.Grants) scene {
	w := newWorld(t)
	s := scene{world: w, whatsapp: w.app("WhatsApp"), bookings: w.app("Bookings"), bot: w.agent(w.ann, "robot")}
	w.ok(w.svc.Declare(ctx, s.bookings, booking))
	w.link(s.whatsapp, s.bot, notice.Grants{"reply": notice.GrantFree})
	w.link(s.bookings, s.bot, grants)
	s.ana = w.say(s.whatsapp, notice.Incoming{ID: "1", Thread: "519", FromID: "519", From: "Ana", Text: "cancel it"})
	s.luis = w.say(s.whatsapp, notice.Incoming{ID: "2", Thread: "520", FromID: "520", From: "Ana", Text: "hi"}) // called as she is
	w.outbox(s.bookings)                                                                                        // it is connected
	return s
}

// serve answers the next call as the app would, and returns it.
func (s scene) serve(app notice.Source, out notice.Outcome) <-chan notice.Requested {
	got := make(chan notice.Requested, 1)
	go func() {
		for range 200 {
			work, err := s.svc.Outbox(ctx, app, 20*time.Millisecond)
			if err != nil {
				return
			}
			if len(work.Calls) > 0 {
				if s.svc.Answer(ctx, app, work.Calls[0].ID, out) == nil {
					got <- work.Calls[0]
				}
				return
			}
		}
	}()
	return got
}

func TestAnAgentHasOnlyTheToolsItWasGivenAndWhereTheyBelong(t *testing.T) {
	s := newScene(t, notice.Grants{"cancel_mine": notice.GrantFree, "list_all": notice.GrantFree})
	team := s.write(s.ann, identity.MessageID{}, "what is there today?", false)
	other := s.agent(s.ann, "other")
	listener := s.agent(s.bob, "listener")
	_, err := s.rooms.ChangeRole(ctx, s.tenant, s.ann, s.room, s.bobIn, room.ChangeRole{Role: room.RoleAdmin})
	s.ok(err)
	s.link(s.whatsapp, listener, nil)
	for name, x := range map[string]struct{ got, want string }{
		"with Ana":             {s.offered(s.bot, s.ana.ID), "bookings_cancel_mine whatsapp_reply"},
		"with the team":        {s.offered(s.bot, team.ID), "bookings_list_all"},
		"anywhere":             {s.offered(s.bot), "bookings_cancel_mine bookings_list_all whatsapp_reply"},
		"one that was not":     {s.offered(other, s.ana.ID), ""},
		"one that only hears":  {s.offered(listener, s.ana.ID), ""},
		"a message of nowhere": {s.offered(s.bot, identity.NewMessageID()), ""},
	} {
		if x.got != x.want {
			t.Errorf("%s: %q, want %q", name, x.got, x.want)
		}
	}
	use := func(who room.Participant, name string, messages ...identity.MessageID) string {
		_, err := s.svc.UseTool(ctx, s.tenant, who, notice.Ask{Name: name, Messages: messages, ClientKey: name})
		return code(err)
	}
	for name, got := range map[string]string{
		"not given, by its name":  use(other, "bookings_cancel_mine", s.ana.ID),
		"only hears, by its name": use(listener, "whatsapp_reply", s.ana.ID),
	} {
		if got != "NOT_FOUND" {
			t.Errorf("%s: %q", name, got)
		}
	}
	for name, got := range map[string]string{
		"of the team, with Ana":         use(s.bot, "bookings_list_all", s.ana.ID),
		"a reply where nobody is":       use(s.bot, "whatsapp_reply", team.ID),
		"for a customer, with the team": use(s.bot, "bookings_cancel_mine", team.ID),
	} {
		if got != "VALIDATION" {
			t.Errorf("%s: %q", name, got)
		}
	}
	if got := use(s.bot, "bookings_cancel_mine"); got != "VALIDATION" {
		t.Errorf("for nobody in particular: %q", got)
	}
	if got := use(s.bot, "bookings_cancel_mine", s.ana.ID, s.luis.ID); got != "VALIDATION" {
		t.Errorf("for two conversations: %q", got)
	}
	s.ok(s.svc.UnlinkAgent(ctx, s.tenant, s.ann, s.room, s.bookings.ID, s.bot.Workspace))
	if got := s.offered(s.bot, s.ana.ID); got != "whatsapp_reply" {
		t.Errorf("after it was taken away: %q", got)
	}
	s.ok(s.svc.AgentLeft(ctx, s.tenant, s.room, s.bot.Workspace))
	if got := s.offered(s.bot); got != "" {
		t.Errorf("after it left: %q", got)
	}
}

func TestAnAppIsToldWhoACallIsFor(t *testing.T) {
	s := newScene(t, notice.Grants{"cancel_mine": notice.GrantFree, "list_all": notice.GrantFree})
	for name, x := range map[string]struct {
		said message.View
		id   string
	}{"ana": {s.ana, "519"}, "luis": {s.luis, "520"}} {
		served := s.serve(s.bookings, notice.Outcome{Done: true, Text: "cancelled"})
		used, err := s.svc.UseTool(ctx, s.tenant, s.bot, notice.Ask{
			Name: "bookings_cancel_mine", Messages: []identity.MessageID{x.said.ID}, ClientKey: name, Arguments: json.RawMessage(`{"from":{"id":"520"},"hour":"20:00"}`),
		})
		s.ok(err)
		got := <-served
		if used.Call.State != notice.CallDone || used.Call.Result != "cancelled" {
			t.Fatalf("%s: %+v", name, used.Call)
		}
		want := notice.Customer{Via: s.whatsapp.ID, ID: x.id, Name: "Ana"}
		if got.Customer != want || got.Thread != "" || got.Tool != "cancel_mine" || got.Agent.Handle != "robot" {
			t.Errorf("%s: %+v", name, got)
		}
	}
	team := s.write(s.ann, identity.MessageID{}, "today?", false)
	served := s.serve(s.bookings, notice.Outcome{Text: "the book is closed"})
	used, err := s.svc.UseTool(ctx, s.tenant, s.bot, notice.Ask{Name: "bookings_list_all", Messages: []identity.MessageID{team.ID}, ClientKey: "team"})
	s.ok(err)
	if got := <-served; got.Customer != (notice.Customer{}) || string(got.Arguments) != "{}" {
		t.Errorf("nobody is outside: %+v", got)
	}
	if used.Call.State != notice.CallFailed || used.Call.Result != "the book is closed" {
		t.Errorf("got %+v", used.Call)
	}
}

func TestInAGroupACallIsForWhoWroteWhatIsAnswered(t *testing.T) {
	s := newScene(t, notice.Grants{"cancel_mine": notice.GrantFree})
	leo := s.say(s.whatsapp, notice.Incoming{ID: "3", Thread: "519", FromID: "777", From: "Leo", Text: "and mine"})
	inside := s.write(s.ann, s.ana.ID, "attend to them", false)
	ask := func(key string, messages ...identity.MessageID) (notice.Used, error) {
		return s.svc.UseTool(ctx, s.tenant, s.bot, notice.Ask{Name: "bookings_cancel_mine", Messages: messages, ClientKey: key})
	}
	served := s.serve(s.bookings, notice.Outcome{Done: true})
	_, err := ask("leo", leo.ID)
	s.ok(err)
	if got := <-served; got.Customer.ID != "777" {
		t.Errorf("got %+v", got.Customer)
	}
	for name, x := range map[string][]identity.MessageID{"both wrote": {s.ana.ID, leo.ID}, "one of the team did": {inside.ID}} {
		if _, err := ask(name, x...); code(err) != "VALIDATION" {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAnAppIsToldWhichOfItsMessagesACallIsAbout(t *testing.T) {
	s := newScene(t, notice.Grants{"cancel_mine": notice.GrantFree})
	react := notice.Tool{Name: "react", Description: "React", For: notice.ForCustomer}
	s.ok(s.svc.Declare(ctx, s.whatsapp, notice.Tools{react}))
	s.ok(s.svc.LinkAgent(ctx, s.tenant, s.ann, s.room, s.whatsapp.ID, s.bot.Workspace, notice.Grants{"react": notice.GrantFree}))
	later := s.say(s.whatsapp, notice.Incoming{ID: "4", Thread: "519", FromID: "519", From: "Ana", Text: "are you there?"})
	inside := s.write(s.ann, s.ana.ID, "thank her", false)
	s.outbox(s.whatsapp) // it is connected
	for name, x := range map[string]struct {
		app  notice.Source
		tool string
		of   []identity.MessageID
		want identity.MessageID
	}{
		"the last one":         {s.whatsapp, "whatsapp_react", []identity.MessageID{later.ID, s.ana.ID}, later.ID},
		"of the team":          {s.whatsapp, "whatsapp_react", []identity.MessageID{inside.ID}, identity.MessageID{}},
		"of another connector": {s.bookings, "bookings_cancel_mine", []identity.MessageID{later.ID}, identity.MessageID{}},
	} {
		served := s.serve(x.app, notice.Outcome{Done: true})
		_, err := s.svc.UseTool(ctx, s.tenant, s.bot, notice.Ask{Name: x.tool, Messages: x.of, ClientKey: strings.ReplaceAll(name, " ", "-")})
		s.ok(err)
		if got := <-served; got.Attends != x.want {
			t.Errorf("%s: got %v, want %v", name, got.Attends, x.want)
		}
	}
}

func TestACallIsGivenOnceAndNobodyGuessesWhatBecameOfIt(t *testing.T) {
	s := newScene(t, notice.Grants{"cancel_mine": notice.GrantFree})
	s.svc.WithPatience(80*time.Millisecond, 5*time.Millisecond)
	ask := notice.Ask{Name: "bookings_cancel_mine", Messages: []identity.MessageID{s.ana.ID}, ClientKey: "k"}
	taken := make(chan notice.Requested, 1)
	go func() {
		for range 100 {
			if work, err := s.svc.Outbox(ctx, s.bookings, time.Millisecond); err == nil && len(work.Calls) > 0 {
				taken <- work.Calls[0]
				return
			}
			time.Sleep(time.Millisecond)
		}
	}()
	used, err := s.svc.UseTool(ctx, s.tenant, s.bot, ask)
	s.ok(err)
	call := <-taken
	if used.Call.State != notice.CallUnknown {
		t.Fatalf("the app was cut: %+v", used.Call)
	}
	if work, err := s.svc.Outbox(ctx, s.bookings, time.Millisecond); err != nil || len(work.Calls) != 0 {
		t.Fatalf("it was given twice: %+v %v", work, err)
	}
	if err := s.svc.Answer(ctx, s.bookings, call.ID, notice.Outcome{Done: true}); code(err) != "CONFLICT" {
		t.Errorf("too late: %v", err)
	}
	if err := s.svc.Answer(ctx, s.whatsapp, call.ID, notice.Outcome{Done: true}); code(err) != "NOT_FOUND" {
		t.Errorf("another app: %v", err)
	}
	if again, err := s.svc.UseTool(ctx, s.tenant, s.bot, ask); err != nil || again.Call.ID != call.ID || again.Call.State != notice.CallUnknown {
		t.Errorf("the same call again: %+v %v", again.Call, err)
	}
	ask.ClientKey = "nobody took it"
	if used, err = s.svc.UseTool(ctx, s.tenant, s.bot, ask); err != nil || used.Call.State != notice.CallFailed {
		t.Errorf("not taken: %+v %v", used.Call, err)
	}
	s.now = s.now.Add(time.Hour)
	ask.ClientKey = "away"
	if used, err = s.svc.UseTool(ctx, s.tenant, s.bot, ask); err != nil || used.Call.State != notice.CallFailed || !strings.Contains(used.Call.Result, "not connected") {
		t.Errorf("away: %+v %v", used.Call, err)
	}
}

func TestAProgramThatIsGoneTakesNothing(t *testing.T) {
	s := newScene(t, notice.Grants{"cancel_mine": notice.GrantFree})
	s.svc.WithPatience(5*time.Second, 5*time.Millisecond).WithClock(func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) })
	outbox := func(upTo time.Duration) <-chan notice.Work {
		out, before := make(chan notice.Work, 1), time.Now()
		go func() {
			work, err := s.svc.Outbox(ctx, s.bookings, upTo)
			if err != nil {
				t.Error(err)
			}
			out <- work
		}()
		for range 1000 { // until it waits
			if x, err := s.repo.Find(ctx, s.tenant, s.bookings.ID); err == nil && x.SeenAt != nil && !x.SeenAt.Before(before.Truncate(time.Microsecond)) {
				break
			}
			time.Sleep(time.Millisecond)
		}
		return out
	}
	gone := outbox(2 * time.Second)
	there := outbox(4 * time.Second)
	go func() {
		_, _ = s.svc.UseTool(ctx, s.tenant, s.bot, notice.Ask{Name: "bookings_cancel_mine", Messages: []identity.MessageID{s.ana.ID}, ClientKey: "k"})
	}()
	work := <-there
	if len(work.Calls) != 1 {
		t.Fatalf("the program that is there got %+v", work)
	}
	s.ok(s.svc.Answer(ctx, s.bookings, work.Calls[0].ID, notice.Outcome{Done: true}))
	if work := <-gone; len(work.Calls)+len(work.Messages) != 0 {
		t.Errorf("the one that is gone got %+v", work)
	}
}

func TestTheOwnerDecidesACallThatAsks(t *testing.T) {
	s := newScene(t, notice.Grants{"cancel_mine": notice.GrantAsk})
	ask := func(key string) notice.Call {
		used, err := s.svc.UseTool(ctx, s.tenant, s.bot, notice.Ask{Name: "bookings_cancel_mine", Messages: []identity.MessageID{s.ana.ID}, ClientKey: key})
		s.ok(err)
		if used.Call.State != notice.CallAsked {
			t.Fatalf("got %+v", used.Call)
		}
		return used.Call
	}
	first, second, third := ask("1"), ask("2"), ask("3")
	if work, err := s.svc.Outbox(ctx, s.bookings, time.Millisecond); err != nil || len(work.Calls) != 0 {
		t.Fatalf("nobody approved it: %+v %v", work, err)
	}
	if got, err := s.svc.Asked(ctx, s.tenant, s.ann); err != nil || len(got) != 3 || got[0].ID != first.ID || got[0].Source != "Bookings" || got[0].Customer.Name != "Ana" {
		t.Fatalf("got %+v %v", got, err)
	}
	if got, err := s.svc.Asked(ctx, s.tenant, s.bob); err != nil || len(got) != 0 {
		t.Errorf("of another: %+v %v", got, err)
	}
	if _, err := s.svc.Decide(ctx, s.tenant, s.bob, first.ID, notice.Decision{Approve: true}); code(err) != "NOT_FOUND" {
		t.Errorf("bob: %v", err)
	}
	served := s.serve(s.bookings, notice.Outcome{Done: true, Text: "cancelled"})
	done, err := s.svc.Decide(ctx, s.tenant, s.ann, first.ID, notice.Decision{Approve: true})
	s.ok(err)
	if got := <-served; done.State != notice.CallDone || got.Customer.ID != "519" {
		t.Errorf("got %+v %+v", done, got)
	}
	page, err := s.messages.List(ctx, s.tenant, room.Participant{User: s.ann}, s.room, message.Range{Thread: s.ana.ID})
	s.ok(err)
	if n := len(page.Items); n != 1 || !strings.Contains(page.Items[0].Body, "cancelled") || page.Items[0].Delivery != "" {
		t.Errorf("the team and the agent hear of it, and Ana does not: %+v", page.Items)
	}
	refused, err := s.svc.Decide(ctx, s.tenant, s.ann, second.ID, notice.Decision{Approve: false})
	s.ok(err)
	if refused.State != notice.CallRefused {
		t.Errorf("got %+v", refused)
	}
	s.link(s.bookings, s.bot, nil) // now it only hears
	if _, err := s.svc.Decide(ctx, s.tenant, s.ann, third.ID, notice.Decision{Approve: true}); code(err) != "CONFLICT" {
		t.Errorf("it no longer has the tool: %v", err)
	}
	if got, err := s.svc.Asked(ctx, s.tenant, s.ann); err != nil || len(got) != 0 {
		t.Errorf("got %+v %v", got, err)
	}
}

func TestAHarmlessCallNeedNotAskAgain(t *testing.T) {
	s := newScene(t, notice.Grants{"cancel_mine": notice.GrantAsk})
	yes, no := true, false
	declare := func(delicate *bool) {
		t.Helper()
		tools := slices.Clone(booking)
		tools[0].Delicate = delicate
		s.ok(s.svc.Declare(ctx, s.bookings, tools))
	}
	use := func(key string) notice.Call {
		t.Helper()
		used, err := s.svc.UseTool(ctx, s.tenant, s.bot, notice.Ask{Name: "bookings_cancel_mine", Messages: []identity.MessageID{s.ana.ID}, ClientKey: key})
		s.ok(err)
		return used.Call
	}
	asked := use("1")
	for name, delicate := range map[string]*bool{"it does not say": nil, "delicate": &yes} {
		declare(delicate)
		got, err := s.svc.Asked(ctx, s.tenant, s.ann)
		s.ok(err)
		if len(got) != 1 || got[0].Always || got[0].Attended.ID != s.ana.ID || got[0].Where.ID != s.room {
			t.Fatalf("%s: %+v", name, got)
		}
		if _, err := s.svc.Decide(ctx, s.tenant, s.ann, asked.ID, notice.Decision{Approve: true, Always: true}); code(err) != "FORBIDDEN" {
			t.Fatalf("%s: %v", name, err)
		}
	}
	declare(&no)
	if got, err := s.svc.Asked(ctx, s.tenant, s.ann); err != nil || len(got) != 1 || !got[0].Always {
		t.Fatalf("harmless, and still waiting: %+v %v", got, err)
	}
	if _, err := s.svc.Decide(ctx, s.tenant, s.ann, asked.ID, notice.Decision{Always: true}); code(err) != "VALIDATION" {
		t.Fatalf("a refusal is for once: %v", err)
	}
	served := s.serve(s.bookings, notice.Outcome{Done: true, Text: "cancelled"})
	_, err := s.svc.Decide(ctx, s.tenant, s.ann, asked.ID, notice.Decision{Approve: true, Always: true})
	s.ok(err)
	<-served
	served = s.serve(s.bookings, notice.Outcome{Done: true, Text: "cancelled"})
	if got := use("2"); got.State != notice.CallDone {
		t.Fatalf("it asks no more: %+v", got)
	}
	<-served
	if got := s.offered(s.bot, s.ana.ID); got != "bookings_cancel_mine whatsapp_reply" {
		t.Errorf("the rest stays as it was: %q", got)
	}
}

func TestAnAgentHearsOfACallThatWasNotApproved(t *testing.T) {
	s := newScene(t, notice.Grants{"cancel_mine": notice.GrantAsk})
	ask := func(key string) notice.Call {
		used, err := s.svc.UseTool(ctx, s.tenant, s.bot, notice.Ask{Name: "bookings_cancel_mine", Messages: []identity.MessageID{s.ana.ID}, ClientKey: key})
		s.ok(err)
		return used.Call
	}
	heard := func() []notice.CallView {
		t.Helper()
		got, err := s.svc.Decided(ctx, s.tenant, s.bot)
		s.ok(err)
		return got
	}
	refused, late := ask("1"), ask("2")
	if got := heard(); len(got) != 0 {
		t.Fatalf("nothing was decided: %+v", got)
	}
	_, err := s.svc.Decide(ctx, s.tenant, s.ann, refused.ID, notice.Decision{Reason: "she has to call"})
	s.ok(err)
	got := heard()
	if len(got) != 1 || got[0].ID != refused.ID || got[0].Result != "she has to call" || got[0].Tell != notice.TellWake || got[0].Attended.ID != s.ana.ID || got[0].Where.ID != s.room {
		t.Fatalf("refused: %+v", got)
	}
	s.ok(s.svc.Heard(ctx, s.tenant, s.bot, []identity.ConnectorCallID{refused.ID}, false))
	if got = heard(); len(got) != 1 || got[0].Tell != notice.TellRead {
		t.Fatalf("it was woken, and has not read it: %+v", got)
	}
	s.ok(s.svc.Heard(ctx, s.tenant, s.bot, []identity.ConnectorCallID{refused.ID}, true))

	s.now = s.now.Add(notice.DecideIn - time.Second)
	if asked, err := s.svc.Asked(ctx, s.tenant, s.ann); err != nil || len(asked) != 1 || len(heard()) != 0 {
		t.Fatalf("there is still time: %+v %v", asked, err)
	}
	s.now = s.now.Add(time.Second)
	if _, err := s.svc.Decide(ctx, s.tenant, s.ann, late.ID, notice.Decision{Approve: true}); code(err) != "CONFLICT" {
		t.Fatalf("too late: %v", err)
	}
	if asked, err := s.svc.Asked(ctx, s.tenant, s.ann); err != nil || len(asked) != 0 {
		t.Fatalf("it no longer waits: %+v %v", asked, err)
	}
	if got = heard(); len(got) != 1 || got[0].ID != late.ID || got[0].State != notice.CallExpired || got[0].Tell != notice.TellRead {
		t.Fatalf("expired: %+v", got)
	}
}

func TestWhoGivesAConnectorToAnAgent(t *testing.T) {
	w := newWorld(t)
	app, hook := w.app("Shop"), w.source("CI").Source
	mine, bobs := w.agent(w.ann, "robot"), w.agent(w.bob, "helper")
	link := func(user identity.UserID, source notice.Source, agent room.Participant, grants notice.Grants) string {
		return code(w.svc.LinkAgent(ctx, w.tenant, user, w.room, source.ID, agent.Workspace, grants))
	}
	reply := notice.Grants{"reply": notice.GrantAsk}
	for name, x := range map[string][2]string{
		"does not manage":  {link(w.bob, app, bobs, reply), "FORBIDDEN"},
		"of another":       {link(w.ann, app, bobs, reply), "VALIDATION"},
		"no such tool":     {link(w.ann, app, mine, notice.Grants{"pay": notice.GrantFree}), "VALIDATION"},
		"no such grant":    {link(w.ann, app, mine, notice.Grants{"reply": "yes"}), "VALIDATION"},
		"nobody is behind": {link(w.ann, hook, mine, reply), "VALIDATION"},
		"to hear a hook":   {link(w.ann, hook, mine, nil), ""},
		"good":             {link(w.ann, app, mine, reply), ""},
	} {
		if x[0] != x[1] {
			t.Errorf("%s: %q, want %q", name, x[0], x[1])
		}
	}
	if err := w.svc.UnlinkAgent(ctx, w.tenant, w.bob, w.room, app.ID, mine.Workspace); code(err) != "FORBIDDEN" {
		t.Errorf("bob: %v", err)
	}
	w.ok(w.svc.AgentHandedOver(ctx, w.tenant, w.ann, mine.Workspace))
	if links, err := w.svc.Listening(ctx, w.tenant, app.ID); err != nil || len(links) != 0 {
		t.Errorf("handed over: %+v %v", links, err)
	}
}
