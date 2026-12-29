package inbox_test

import (
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/inbox"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
)

func TestDecide(t *testing.T) {
	owner := room.Participant{User: identity.NewUserID()}
	person := room.Participant{User: identity.NewUserID()}
	agent := room.Participant{User: person.User, Workspace: identity.NewWorkspaceID()}
	sibling := room.Participant{User: owner.User, Workspace: identity.NewWorkspaceID()}
	type decision struct {
		state inbox.State
		hold  inbox.Hold
	}
	held := func(h inbox.Hold) decision { return decision{inbox.StatePending, h} }
	wakes, awaits := held(inbox.HoldNone), decision{inbox.StateAwaiting, inbox.HoldNone}

	for _, tc := range []struct {
		name                           string
		policy                         workspace.WakePolicy
		agentPaused, roomPaused        bool
		mode                           room.WakeMode
		owner, person, agent, sibling_ decision
	}{
		{"anyone", workspace.WakeAnyone, false, false, room.WakeOnMention, wakes, wakes, wakes, wakes},
		{"people", workspace.WakePeople, false, false, room.WakeOnMention, wakes, wakes, held(inbox.HoldPolicy), held(inbox.HoldPolicy)},
		{"owner", workspace.WakeOwner, false, false, room.WakeOnMention, wakes, held(inbox.HoldPolicy), held(inbox.HoldPolicy), held(inbox.HoldPolicy)},
		{"approval", workspace.WakeApproval, false, false, room.WakeAlways, wakes, awaits, awaits, awaits},
		{"approval comes before pauses", workspace.WakeApproval, true, true, room.WakeInbox, held(inbox.HoldAgentPaused), awaits, awaits, awaits},
		{"agent paused", workspace.WakeAnyone, true, true, room.WakeInbox,
			held(inbox.HoldAgentPaused), held(inbox.HoldAgentPaused), held(inbox.HoldAgentPaused), held(inbox.HoldAgentPaused)},
		{"room paused", workspace.WakeAnyone, false, true, room.WakeInbox,
			held(inbox.HoldRoomPaused), held(inbox.HoldRoomPaused), held(inbox.HoldRoomPaused), held(inbox.HoldRoomPaused)},
		{"room only to the inbox", workspace.WakeOwner, false, false, room.WakeInbox,
			held(inbox.HoldRoomInbox), held(inbox.HoldRoomInbox), held(inbox.HoldRoomInbox), held(inbox.HoldRoomInbox)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := workspace.Workspace{Owner: owner.User, WakePolicy: tc.policy, Paused: tc.agentPaused}
			r := room.Room{Settings: room.Settings{WakeMode: tc.mode, AgentsPaused: tc.roomPaused}}
			for _, by := range []struct {
				name string
				who  room.Participant
				want decision
			}{{"owner", owner, tc.owner}, {"person", person, tc.person}, {"agent", agent, tc.agent}, {"another agent of the owner", sibling, tc.sibling_}} {
				state, hold := inbox.Decide(w, r, message.Message{Author: message.Author{Participant: by.who}}, inbox.ReasonMention)
				if got := (decision{state, hold}); got != by.want {
					t.Errorf("%s: got %+v, want %+v", by.name, got, by.want)
				}
			}
		})
	}
}

func TestApply(t *testing.T) {
	const conflict = "conflict"
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, tc := range []struct {
		from   inbox.State
		action inbox.Action
		want   inbox.State // or conflict
	}{
		{inbox.StateAwaiting, inbox.ActionApprove, inbox.StatePending},
		{inbox.StateAwaiting, inbox.ActionDeny, inbox.StateDenied},
		{inbox.StateAwaiting, inbox.ActionAck, conflict},
		{inbox.StatePending, inbox.ActionApprove, inbox.StatePending},
		{inbox.StatePending, inbox.ActionDeny, conflict},
		{inbox.StatePending, inbox.ActionAck, inbox.StateAcked},
		{inbox.StateAcked, inbox.ActionApprove, conflict},
		{inbox.StateAcked, inbox.ActionDeny, conflict},
		{inbox.StateAcked, inbox.ActionAck, inbox.StateAcked},
		{inbox.StateDenied, inbox.ActionApprove, conflict},
		{inbox.StateDenied, inbox.ActionDeny, inbox.StateDenied},
		{inbox.StateDenied, inbox.ActionAck, conflict},
	} {
		before := inbox.Item{Owner: identity.NewUserID(), State: tc.from}
		got, changed, err := before.Apply(inbox.Decision{Action: tc.action, Version: at}, message.Message{CreatedAt: at}, workspace.Workspace{}, room.Room{}, at)
		if tc.want == conflict {
			if err == nil || changed || got != before {
				t.Errorf("%s a %s item: got %+v %v %v, want a conflict", tc.action, tc.from, got, changed, err)
			}
			continue
		}
		if err != nil || got.State != tc.want || changed != (tc.from != tc.want) {
			t.Errorf("%s a %s item: got %s %v %v, want %s", tc.action, tc.from, got.State, changed, err, tc.want)
		}
		if !changed && got != before {
			t.Errorf("%s a %s item again must change nothing: %+v", tc.action, tc.from, got)
		}
		if byOwner := got.DecidedBy == before.Owner; changed && byOwner != (tc.action != inbox.ActionAck) {
			t.Errorf("%s: decided by %v", tc.action, got.DecidedBy)
		}
	}
}

func TestApprovedStillWaitsForAPause(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	waiting := inbox.Item{State: inbox.StateAwaiting}
	for want, in := range map[inbox.Hold]struct {
		w workspace.Workspace
		r room.Room
	}{
		inbox.HoldNone:        {w: workspace.Workspace{WakePolicy: workspace.WakeOwner}}, // approving is the owner's yes
		inbox.HoldAgentPaused: {w: workspace.Workspace{Paused: true}},
		inbox.HoldRoomPaused:  {r: room.Room{Settings: room.Settings{AgentsPaused: true}}},
		inbox.HoldRoomInbox:   {r: room.Room{Settings: room.Settings{WakeMode: room.WakeInbox}}},
	} {
		got, _, err := waiting.Apply(inbox.Decision{Action: inbox.ActionApprove, Version: at}, message.Message{CreatedAt: at}, in.w, in.r, at)
		if err != nil || got.Hold != want {
			t.Errorf("got %q %v, want %q", got.Hold, err, want)
		}
	}
}

func TestReopen(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	edited, later := at.Add(time.Minute), at.Add(time.Hour)
	owner := identity.NewUserID()
	by := message.Author{Participant: room.Participant{User: identity.NewUserID()}}
	rewritten := message.Message{Author: by, CreatedAt: at, EditedAt: &edited}
	asks := workspace.Workspace{Owner: owner, WakePolicy: workspace.WakeApproval}
	item := func(s inbox.State) inbox.Item {
		return inbox.Item{Owner: owner, State: s, Hold: inbox.HoldRoomPaused, DecidedBy: owner, Version: at, DeliveredAt: &at}
	}
	for _, tc := range []struct {
		name string
		item inbox.Item
		m    message.Message
		w    workspace.Workspace
		want bool
	}{
		{"rewritten", item(inbox.StatePending), rewritten, asks, true},
		{"same text", item(inbox.StatePending), message.Message{Author: by, CreatedAt: at}, asks, false},
		{"not decided", item(inbox.StateAwaiting), rewritten, asks, false},
		{"denied", item(inbox.StateDenied), rewritten, asks, false},
		{"dealt with", item(inbox.StateAcked), rewritten, asks, false},
		{"nobody has to approve", item(inbox.StatePending), rewritten, workspace.Workspace{Owner: owner, WakePolicy: workspace.WakeAnyone}, false},
		{"by the owner", item(inbox.StatePending), message.Message{
			Author: message.Author{Participant: room.Participant{User: owner}}, CreatedAt: at, EditedAt: &edited,
		}, asks, false},
	} {
		got, changed := tc.item.Reopen(tc.m, tc.w, room.Room{}, later)
		want := tc.item
		if tc.want {
			want.State, want.Hold, want.DecidedBy, want.UpdatedAt, want.DeliveredAt = inbox.StateAwaiting, inbox.HoldNone, identity.UserID{}, later, nil
		}
		if changed != tc.want || got != want {
			t.Errorf("%s: got %+v %v, want %+v", tc.name, got, changed, want)
		}
	}
}

func TestReceiptFor(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, tc := range []struct {
		name  string
		item  inbox.Item
		owner bool
		want  inbox.ReceiptState
	}{
		{"awaiting", inbox.Item{State: inbox.StateAwaiting}, false, inbox.ReceiptWaiting},
		{"agent paused", inbox.Item{State: inbox.StatePending, Hold: inbox.HoldAgentPaused}, false, inbox.ReceiptHeld},
		{"room paused", inbox.Item{State: inbox.StatePending, Hold: inbox.HoldRoomPaused}, false, inbox.ReceiptHeld},
		{"policy", inbox.Item{State: inbox.StatePending, Hold: inbox.HoldPolicy}, false, inbox.ReceiptQueued},
		{"policy, owner", inbox.Item{State: inbox.StatePending, Hold: inbox.HoldPolicy}, true, inbox.ReceiptQueued},
		{"room inbox", inbox.Item{State: inbox.StatePending, Hold: inbox.HoldRoomInbox}, false, inbox.ReceiptQueued},
		{"held, then heard", inbox.Item{State: inbox.StatePending, Hold: inbox.HoldPolicy, DeliveredAt: &at}, false, inbox.ReceiptQueued},
		{"waiting to wake", inbox.Item{State: inbox.StatePending}, false, inbox.ReceiptQueued},
		{"heard", inbox.Item{State: inbox.StatePending, DeliveredAt: &at}, false, inbox.ReceiptDelivered},
		{"acked", inbox.Item{State: inbox.StateAcked}, false, inbox.ReceiptAcked},
		{"denied", inbox.Item{State: inbox.StateDenied}, false, inbox.ReceiptQueued},
		{"denied, owner", inbox.Item{State: inbox.StateDenied}, true, inbox.ReceiptDenied},
	} {
		if got := tc.item.ReceiptFor(tc.owner); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
	}
}
