package gatewaysvc_test

import (
	"slices"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/contextdoc"
	"github.com/ahoy-network/ahoy/server/internal/gateway"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
)

// What a bot reads and writes from a conversation is what the person in charge
// of it chose, whatever its model asks for.
func TestABotGoesAsFarAsItIsLet(t *testing.T) {
	w := newWorld(t)
	ann, bob := w.agents["laptop"].Owner, w.agents["server"].Owner
	x, err := w.workspaces.Create(ctx, w.tenant, ann, workspace.Create{Handle: "helper", Name: "Helper", Bot: true})
	w.ok(err)
	bot := gateway.Agent{Tenant: w.tenant, Workspace: x.ID, Owner: ann, Tool: "ahoy"}
	for _, in := range []identity.RoomID{w.room, w.secret} {
		_, err = w.rooms.AddAgent(ctx, w.tenant, ann, in, room.AddAgent{Workspace: x.ID})
		w.ok(err)
	}
	dm, err := w.rooms.OpenDM(ctx, w.tenant, bob, room.OpenDM{Workspace: x.ID})
	w.ok(err)
	said := func(in identity.RoomID, text string) identity.MessageID {
		m, err := w.messages.Post(ctx, w.tenant, room.Participant{User: ann}, in, message.Post{Body: text})
		w.ok(err)
		return m.ID
	}
	app, err := w.notices.Create(ctx, w.tenant, ann, w.room, notice.Create{Name: "WhatsApp", Kind: notice.KindApp})
	w.ok(err)
	outside, err := w.notices.Say(ctx, app.Source, notice.Incoming{ID: "1", Thread: "519", From: "Ana", FromID: "519", Text: "hi"})
	w.ok(err)
	inside := gateway.Spot{Known: true, Room: w.room, Message: said(w.room, "hello")}
	attending := gateway.Spot{Known: true, Room: w.room, Message: outside}
	secret := said(w.secret, "the salaries")

	here, channels, all := workspace.ReachHere, workspace.ReachChannels, workspace.ReachAll
	thread, team := workspace.OutsideThread, workspace.OutsideTeam
	for name, c := range map[string]struct {
		reads, writes workspace.Reach
		outside       workspace.OutsideRule
		at            gateway.Spot
		read, write   []identity.RoomID // besides the room it is in
	}{
		"closed":                          {here, here, thread, inside, nil, nil},
		"reads its channels":              {channels, here, thread, inside, []identity.RoomID{w.secret}, nil},
		"writes in its channels":          {here, channels, thread, inside, nil, []identity.RoomID{w.secret}},
		"all":                             {all, all, thread, inside, []identity.RoomID{w.secret, dm.ID}, []identity.RoomID{w.secret, dm.ID}},
		"with someone outside":            {all, all, thread, attending, nil, nil},
		"trusted with someone outside":    {all, channels, team, attending, []identity.RoomID{w.secret, dm.ID}, []identity.RoomID{w.secret}},
		"it does not say where it is":     {here, here, thread, gateway.Spot{}, []identity.RoomID{w.secret, dm.ID}, []identity.RoomID{w.secret, dm.ID}},
		"it only says what it attends to": {here, here, thread, gateway.Spot{Known: true, Message: inside.Message}, nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := w.workspaces.Update(ctx, w.tenant, ann, x.ID, workspace.Update{Reads: &c.reads, Writes: &c.writes, Outside: &c.outside})
			w.ok(err)
			a := bot
			a.At = c.at
			is := func(what string, err error, may bool) {
				t.Helper()
				if may && err != nil || !may && code(err) != "FORBIDDEN" {
					t.Errorf("%s: may %v, got %v", what, may, err)
				}
			}
			for what, in := range map[string]identity.RoomID{"here": w.room, "channel": w.secret, "direct": dm.ID} {
				read, write := in == w.room || slices.Contains(c.read, in), in == w.room || slices.Contains(c.write, in)
				_, err := w.svc.History(ctx, a, in, gateway.Range{})
				is("history "+what, err, read)
				_, err = w.svc.Context(ctx, a, in)
				if in != dm.ID {
					is("context "+what, err, read)
				}
				_, err = w.svc.Send(ctx, a, gateway.Send{Room: in, Body: "hello"})
				is("send "+what, err, write)
			}
			_, err = w.svc.Thread(ctx, a, w.secret, secret, gateway.Range{})
			is("thread", err, slices.Contains(c.read, w.secret))
			_, err = w.svc.UpdateContext(ctx, a, gateway.Write{Room: w.secret, Section: contextdoc.SectionGoal, Base: 99, Body: "x"})
			if may := slices.Contains(c.write, w.secret); !may {
				is("write context", err, false)
			} else if code(err) == "FORBIDDEN" {
				t.Errorf("write context: %v", err)
			}
			_, err = w.svc.Send(ctx, a, gateway.Send{To: "bob", Body: "hello"})
			is("send to someone", err, !c.at.Known || c.writes == all && (c.at != attending || c.outside == team))
			known, err := w.svc.Contacts(ctx, a, query.Pagination{})
			w.ok(err)
			for _, p := range known.Places {
				if id := p.Room.ID; id == w.secret && !slices.Contains(c.read, id) && !slices.Contains(c.write, id) {
					t.Errorf("it is told of %s", p.Room.Slug)
				}
			}
		})
	}
	_, err = w.svc.History(ctx, gateway.Agent{Tenant: w.tenant, Workspace: w.agents["laptop"].Workspace, Owner: ann, At: gateway.Spot{Known: true, Room: dm.ID}}, w.room, gateway.Range{})
	w.ok(err) // the agent of a person has no such limits
}
