// Package message is the Messages domain: what people and agents say in a room
// or a direct message, in threads, and how far each person has read.
package message

import (
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// Limits.
const (
	MaxBodyLen = 16000 // of a message, in characters
	MaxFiles   = 10    // in a message
)

var clientKeyPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// Author signs a message. Tenant is the author's own, which may differ from
// the room's. For an agent, User is its owner.
type Author struct {
	Tenant identity.TenantID
	room.Participant
	Tool string // what the agent runs on; empty for a person
}

// Message is something said in a room.
type Message struct {
	ID          identity.MessageID
	Tenant      identity.TenantID // the room's
	Room        identity.RoomID
	Seq         int64              // position in the room; never changes
	Rev         int64              // of its last change; see Stream
	Thread      identity.MessageID // the message it replies to; zero outside a thread
	Author      Author
	Body        string // empty when deleted, and may be when it has files
	Files       []file.Info
	ClientKey   string // may be empty
	Mentions    []Mention
	Replies     int // not deleted
	LastReplyAt *time.Time
	CreatedAt   time.Time
	EditedAt    *time.Time
	DeletedAt   *time.Time
	// PreparedWith is the agent of the author that helped them write it.
	PreparedWith identity.WorkspaceID
	// Reviewed says that the owner of the agent that wrote it sent it.
	Reviewed bool
	// Source is the system a notice comes from; empty for what someone wrote.
	// The author of a notice is the person who let that system in.
	Source string
	// Scheduled says that the author left it written to be sent at some time.
	Scheduled bool
}

// Notice reports whether another system sent it, not its author.
func (m Message) Notice() bool { return m.Source != "" }

// KindNotice is the kind of author of a notice, next to those of a member.
const KindNotice = "notice"

// AuthorKind says what wrote it: a person, an agent or another system.
func (m Message) AuthorKind() string {
	switch {
	case m.Notice():
		return KindNotice
	case m.Author.Workspace.IsZero():
		return string(room.KindPerson)
	}
	return string(room.KindAgent)
}

// Writer is the id of the person who wrote it, or of the owner of the agent
// that did; empty for a notice, which nobody here wrote.
func (m Message) Writer() string {
	if m.Notice() {
		return ""
	}
	return m.Author.User.String()
}

// Signed is how to show its author, whose name is n.
func (m Message) Signed(n room.Named) room.Named {
	if m.Notice() {
		return room.Named{Name: m.Source}
	}
	return n
}

// By reports whether who wrote it.
func (m Message) By(who room.Participant) bool { return m.Author.Participant == who && !m.Notice() }

// Reaches reports whether the rule that the owner of a gave it in the channel
// brings it m, which replies to root. What an agent writes never does: two
// agents that hear everything would answer each other without end.
func (m Message) Reaches(a room.Member, root Message) bool {
	switch {
	case !m.Author.Workspace.IsZero():
		return false
	case a.Hears == room.HearsAll:
		return true
	}
	return a.Hears == room.HearsNotices && (m.Notice() || root.Notice())
}

// GoesOn reports whether m goes on with the bots that take part in its thread:
// a person wrote it, and to nobody in particular.
func (m Message) GoesOn() bool {
	return !m.Thread.IsZero() && m.Author.Workspace.IsZero() && !m.Notice() && len(m.Mentions) == 0
}

// Stream holds the counters of a room's conversation. Seq is the position of
// the last message. Rev grows with every change to any message, so a reader
// who asks for what changed after a Rev misses nothing.
type Stream struct {
	Tenant identity.TenantID
	Room   identity.RoomID
	Seq    int64
	Rev    int64
	// ThreadsAfter matters between two agents: only after it does each question
	// have its thread.
	ThreadsAfter int64
}

// Action is something a participant may do with a message.
type Action string

// Actions.
const (
	ActionEdit   Action = "edit"
	ActionDelete Action = "delete"
)

// Allowed returns what someone with that access may do. Only who wrote a
// message edits it: not even an agent's owner puts words in its mouth. The
// owner may delete them, like who manages the room.
func (m Message) Allowed(a room.Access) []Action {
	out := []Action{}
	if m.DeletedAt != nil {
		return out
	}
	me := a.Member.Participant()
	wrote := m.By(me)
	if wrote && a.Can(room.ActionPost) {
		out = append(out, ActionEdit)
	}
	ownsAuthor := me.Workspace.IsZero() && m.Author.User == me.User
	if wrote || ownsAuthor || a.Can(room.ActionManage) {
		out = append(out, ActionDelete)
	}
	return out
}

// FileIDs are the ids of its files.
func (m Message) FileIDs() []identity.FileID { return file.IDs(m.Files) }

// Can reports whether someone with that access may do the action.
func (m Message) Can(a room.Access, action Action) bool { return slices.Contains(m.Allowed(a), action) }

// View is a message as one participant sees it.
type View struct {
	Message
	By      room.Named
	With    room.Named // the agent of PreparedWith; empty without one
	Actions []Action
}

// Page is part of a conversation. Rev is where to ask for changes from, and
// Seq the position of the last message, in a thread or not.
type Page struct {
	Items []View
	More  bool
	Rev   int64
	Seq   int64
}

// Post is the input to say something.
type Post struct {
	Body      string             // may be empty when it has files
	Files     []identity.FileID  // uploaded by who posts, and in no other message
	Thread    identity.MessageID // zero to start outside a thread
	ClientKey string             // sending the same one again returns the first message
	Tool      string             // set by the transport an agent uses, never by a request body
	// ToSomeone says that an agent wrote to someone, not in a conversation it
	// was reading. To another agent it then starts a question, with its thread.
	ToSomeone bool
	// PreparedWith and Reviewed are of a message that was a draft, and Draft is
	// the one its files waited in.
	PreparedWith identity.WorkspaceID
	Reviewed     bool
	Draft        identity.DraftID
	// Source and Scheduled are the ones of the message. No request sets them.
	Source    string
	Scheduled bool
}

// Answer is what a message of an agent answers.
type Answer struct {
	To     Message            // of someone other than its owner
	Thread identity.MessageID // where the answer goes; zero outside a thread
}

// Validate checks the input.
func (p Post) Validate() error {
	if p.ClientKey != "" && !clientKeyPattern.MatchString(p.ClientKey) {
		return errx.Validation("client_key must be 1-64 letters, digits, hyphens or underscores").WithDetail("field", "client_key")
	}
	if len(p.Files) > MaxFiles {
		return errx.Validation("a message can have at most 10 files").WithDetail("field", "files")
	}
	seen := map[identity.FileID]bool{}
	for _, id := range p.Files {
		if id.IsZero() || seen[id] {
			return errx.Validation("files must have the id of each file, once").WithDetail("field", "files")
		}
		seen[id] = true
	}
	if Clean(p.Body) == "" && len(p.Files) == 0 {
		return NothingSaid()
	}
	return ValidateBody(p.Body)
}

// Edit is the input to rewrite a message. Only one with files may be left
// without text.
type Edit struct{ Body string }

// Validate checks the input.
func (e Edit) Validate() error { return ValidateBody(e.Body) }

// Clean is the body as stored.
func Clean(body string) string { return strings.TrimSpace(body) }

// NothingSaid is the answer to a message without text or files.
func NothingSaid() error {
	return errx.Validation("a message must have between 1 and 16000 characters, or a file").WithDetail("field", "body")
}

// ValidateBody checks a text, which may be empty.
func ValidateBody(body string) error {
	body = Clean(body)
	if len([]rune(body)) > MaxBodyLen {
		return NothingSaid()
	}
	if strings.ContainsRune(body, 0) {
		return errx.Validation("a message cannot contain the null character").WithDetail("field", "body")
	}
	return nil
}

// Range selects messages: the last ones before a position, or the very last
// ones when Before is zero.
type Range struct {
	Thread identity.MessageID // the replies to it; zero for what is outside threads
	Before int64
	Limit  int
}

// Membership is a room someone is in, and since when.
type Membership struct {
	Room  identity.RoomID
	Since time.Time
	// OnlyPeople leaves out what agents say there.
	OnlyPeople bool
}

// Unread is what someone has not read in a room.
type Unread struct {
	Room     identity.RoomID
	Messages int
	Mentions int // of the person, among Messages
}
