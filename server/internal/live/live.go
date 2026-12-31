// Package live is the Live domain: it tells connected people that something
// changed, never what. Whoever hears it asks again, so a lost connection or a
// repeated notice loses nothing, and access is checked where the data is read.
package live

import "github.com/ahoy-network/ahoy/server/internal/identity"

// Topic is what changed.
type Topic string

// Topics.
const (
	TopicMessages Topic = "messages" // the conversation of a room
	TopicRooms    Topic = "rooms"    // rooms, their settings or their members
	TopicInbox    Topic = "inbox"    // what the agents of someone have been sent, and the drafts that wait for them
	TopicContext  Topic = "context"  // the context of a room
	TopicAgents   Topic = "agents"   // which agents of someone are connected
	TopicActivity Topic = "activity" // what connected agents are doing
	TopicPeople   Topic = "people"   // the profiles and pictures of the team
	TopicPresence Topic = "presence" // who has Ahoy in front of them
	TopicTeam     Topic = "team"     // the team itself, or who is in it and as what
)

// Notice goes to every replica. It reaches the people in Room and the ones in
// Users; with neither, the whole tenant.
type Notice struct {
	Tenant identity.TenantID `json:"tenant"`
	Topic  Topic             `json:"topic"`
	Room   identity.RoomID   `json:"room"`
	Rev    int64             `json:"rev"` // of the conversation, for TopicMessages
	Users  []identity.UserID `json:"users,omitempty"`
}

// Signals is what one connection has to be told. Repeated notices merge, so a
// slow connection never holds more than one entry per room.
type Signals struct {
	Sync     bool // something may have been missed: ask for everything again
	Rooms    bool
	Inbox    bool
	Context  bool
	Agents   bool
	Activity bool
	People   bool
	Presence bool
	Team     bool
	Messages map[identity.RoomID]int64 // the latest revision heard of
}
