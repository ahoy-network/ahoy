// Package inbox is the Inbox domain: what each agent has been sent, and
// whether it wakes the agent. Everything stays in the inbox; the rules only
// decide about waking.
package inbox

import (
	"slices"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
)

// Reason is why a message is in an inbox.
type Reason string

// Reasons.
const (
	ReasonMention Reason = "mention" // it mentions the agent
	ReasonDM      Reason = "dm"      // it was said in a direct message with the agent
	ReasonReply   Reason = "reply"   // it answers, in its thread, something the agent said in a room
	ReasonThread  Reason = "thread"  // a person goes on in a thread of a room where the bot answered or was called
	ReasonAlways  Reason = "always"  // the room sends everything to its agents, or its owner wants it to hear everything
	ReasonNotice  Reason = "notice"  // its owner wants it to hear the notices, and what is said about them
)

// State is where an item is.
type State string

// States.
const (
	StateAwaiting State = "awaiting_approval" // the owner has not decided yet
	StatePending  State = "pending"           // for the agent to read
	StateAcked    State = "acked"             // dealt with
	StateDenied   State = "denied"            // the owner said no
)

// Hold is why an item does not wake the agent; empty when it does.
type Hold string

// Holds.
const (
	HoldNone        Hold = ""
	HoldAgentPaused Hold = "agent_paused"
	HoldRoomPaused  Hold = "room_paused"
	HoldRoomInbox   Hold = "room_inbox" // the room's wake mode
	HoldPolicy      Hold = "policy"     // the owner's wake policy
)

// Item is a message sent to an agent. There is one per agent and message.
type Item struct {
	ID        identity.InboxItemID
	Tenant    identity.TenantID // of the room
	Owner     identity.UserID   // of the agent
	Workspace identity.WorkspaceID
	Room      identity.RoomID
	Message   identity.MessageID
	Thread    identity.MessageID // the conversation it is in; see ThreadOf
	Reason    Reason
	State     State
	Hold      Hold
	DecidedBy identity.UserID // who approved or denied; zero when nobody had to
	Version   time.Time       // of the text it was let through with; see VersionOf
	CreatedAt time.Time
	UpdatedAt time.Time
	// DeliveredAt is when the agent heard of it; nil until then. The item is
	// still pending: only the agent or its owner closes it.
	DeliveredAt *time.Time
}

// Waking says whether the item has to wake the agent.
func (i Item) Waking() bool {
	return i.State == StatePending && i.Hold == HoldNone && i.DeliveredAt == nil
}

// VersionOf says which text of m this is: when it was written.
func VersionOf(m message.Message) time.Time {
	if m.EditedAt != nil {
		return *m.EditedAt
	}
	return m.CreatedAt
}

// ThreadOf is the thread that m, said in r, is in or begins. What a person says
// in a direct message goes on with what was said before, and has none.
func ThreadOf(m message.Message, r room.Room) identity.MessageID {
	if m.Thread.IsZero() && (r.Kind != room.KindDM || !m.Author.Workspace.IsZero()) {
		return m.ID
	}
	return m.Thread
}

// Decide says what happens with m, sent to w in r for a reason. Approval comes
// first: a pause must not let through what the owner has not approved. The rest
// of the policy is about who writes: a notice that the owner chose to hear
// passes it.
func Decide(w workspace.Workspace, r room.Room, m message.Message, why Reason) (State, Hold) {
	author, byOwner := m.Author, m.By(room.Participant{User: w.Owner})
	if w.WakePolicy == workspace.WakeApproval && !byOwner {
		return StateAwaiting, HoldNone
	}
	if hold := Held(w, r); hold != HoldNone {
		return StatePending, hold
	}
	if m.Notice() && why == ReasonNotice {
		return StatePending, HoldNone
	}
	if (w.WakePolicy == workspace.WakePeople && !author.Workspace.IsZero()) || (w.WakePolicy == workspace.WakeOwner && !byOwner) {
		return StatePending, HoldPolicy
	}
	return StatePending, HoldNone
}

// Held is what keeps w from waking in r, whoever writes.
func Held(w workspace.Workspace, r room.Room) Hold {
	switch {
	case w.Paused:
		return HoldAgentPaused
	case r.AgentsPaused:
		return HoldRoomPaused
	case r.WakeMode == room.WakeInbox:
		return HoldRoomInbox
	}
	return HoldNone
}

// ReceiptState is what the author of a message sees of one agent's item. It
// says less than the item: holds and decisions belong to the agent's owner.
type ReceiptState string

// Receipt states.
const (
	ReceiptWaiting   ReceiptState = "waiting"   // for its owner's permission
	ReceiptQueued    ReceiptState = "queued"    // in the inbox, not told to the agent yet
	ReceiptHeld      ReceiptState = "held"      // the agent or the room is paused
	ReceiptDelivered ReceiptState = "delivered" // the agent heard of it
	ReceiptAcked     ReceiptState = "acked"     // dealt with
	ReceiptDenied    ReceiptState = "denied"    // the owner said no
)

// Receipt is what happened to a message in one agent's inbox.
type Receipt struct {
	Workspace identity.WorkspaceID
	Agent     room.Named
	State     ReceiptState
}

// ReceiptFor is what the item looks like to someone who is not necessarily
// the agent's owner. Only the owner sees a denial; to anyone else it is as if
// the item still waited in the inbox. The owner's wake policy and the room's
// wake mode are never told apart: both are queued.
func (i Item) ReceiptFor(owner bool) ReceiptState {
	switch i.State {
	case StateAwaiting:
		return ReceiptWaiting
	case StateAcked:
		return ReceiptAcked
	case StateDenied:
		if owner {
			return ReceiptDenied
		}
		return ReceiptQueued
	}
	switch {
	case i.Hold == HoldAgentPaused || i.Hold == HoldRoomPaused:
		return ReceiptHeld
	case i.Hold == HoldNone && i.DeliveredAt != nil:
		return ReceiptDelivered
	}
	return ReceiptQueued
}

// Action is something the owner may do with an item.
type Action string

// Actions.
const (
	ActionApprove Action = "approve"
	ActionDeny    Action = "deny"
	ActionAck     Action = "ack"
)

// Allowed returns what can be done with the item.
func (i Item) Allowed() []Action {
	switch i.State {
	case StateAwaiting:
		return []Action{ActionApprove, ActionDeny}
	case StatePending:
		return []Action{ActionAck}
	}
	return []Action{}
}

// result is the state an action leads to.
func (a Action) result() State {
	switch a {
	case ActionApprove:
		return StatePending
	case ActionDeny:
		return StateDenied
	}
	return StateAcked
}

// Decision is what the owner of an agent decides about an item.
type Decision struct {
	Action  Action
	Version time.Time // of the text they read; only to approve
}

// Validate checks the decision.
func (d Decision) Validate() error {
	if d.Action == ActionApprove && d.Version.IsZero() {
		return errx.Validation("version is required to approve").WithDetail("field", "version")
	}
	return nil
}

// Apply returns the item after its owner decides about it at a moment, and
// whether it changed: doing it twice is a no-op. Only the text the owner read
// can be approved, and it still waits for a pause to end.
func (i Item) Apply(d Decision, m message.Message, w workspace.Workspace, r room.Room, at time.Time) (Item, bool, error) {
	if d.Action == ActionApprove && !d.Version.Equal(VersionOf(m)) {
		return i, false, errx.Conflict("this message has changed; read it again before approving it")
	}
	if i.State == d.Action.result() {
		return i, false, nil
	}
	if !slices.Contains(i.Allowed(), d.Action) {
		return i, false, errx.Conflict("this message is already " + string(i.State))
	}
	i.State, i.UpdatedAt = d.Action.result(), at
	if d.Action != ActionAck {
		i.DecidedBy = i.Owner
	}
	if d.Action == ActionApprove {
		i.Hold, i.Version = Held(w, r), d.Version
	}
	return i, true, nil
}

// Reopen returns the item after its message is rewritten, and whether it
// changed: an approval is for one text, so a new one needs its own.
func (i Item) Reopen(m message.Message, w workspace.Workspace, r room.Room, at time.Time) (Item, bool) {
	if i.State != StatePending || i.Version.Equal(VersionOf(m)) {
		return i, false
	}
	if state, _ := Decide(w, r, m, i.Reason); state != StateAwaiting {
		return i, false
	}
	i.State, i.Hold, i.DecidedBy, i.UpdatedAt, i.DeliveredAt = StateAwaiting, HoldNone, identity.UserID{}, at, nil
	return i, true
}

// View is an item with what it is about.
type View struct {
	Item
	Agent room.Named
	Room  room.Room
	Said  message.Message
	By    room.Named
}

// Filter selects items. Zero fields select everything.
type Filter struct {
	State     State
	Workspace identity.WorkspaceID
	Items     []identity.InboxItemID
	Waking    bool // only what has to wake its agent; see Item.Waking
	Place     int  // only the conversations of that environment; see Share
}

// Validate checks the filter.
func (f Filter) Validate() error {
	switch f.State {
	case "", StateAwaiting, StatePending, StateAcked, StateDenied:
		return nil
	}
	return errx.Validation("state must be awaiting_approval, pending, acked or denied").WithDetail("field", "state")
}
