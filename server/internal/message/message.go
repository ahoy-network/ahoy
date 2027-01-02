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
	// Outsider is who wrote it, someone outside of Ahoy who came through Source.
	Outsider string
	// OutsiderID tells them from others with that name, among those who write
	// through Via. Names are chosen; what someone may do goes by these two.
	OutsiderID string
	// Via is the source that brought it, in the domain of notices.
	Via identity.NoticeSourceID
	// Ours says that the outsider is of the team, who wrote from another program.
	Ours bool
	// Quiet says that Via brought it to be read, and that no agent has to do
	// anything about it.
	Quiet bool
	// Wait is how many seconds whoever wrote it may take to write the rest, as
	// Via says. A bot gives them before it answers.
	Wait int
	// Steer says that it joins what the agent is doing, and does not wait until
	// that ends. It counts only from the owner to their own agent.
	Steer bool
	// Outside is who is at the other end of its thread, outside of Ahoy; empty
	// when nobody is. The message that begins the thread decides it.
	Outside string
	// Delivery is what became of a message sent to them; empty for one that
	// stays here, whatever thread it is in.
	Delivery      Delivery
	DeliveryError string // of a failed one, as whoever sends it says it
}

// Delivery is what became of a message sent outside.
type Delivery string

// Deliveries.
const (
	DeliveryWaiting Delivery = "waiting"
	DeliverySent    Delivery = "sent"
	DeliveryFailed  Delivery = "failed"
)

// MaxDeliveryError is how much is kept of why one failed.
const MaxDeliveryError = 300

// Notice reports whether it came through another system, and its author only
// let that system in.
func (m Message) Notice() bool { return m.Source != "" }

// Kinds of author that are not members.
const (
	KindNotice  = "notice"
	KindOutside = "outside"
)

// AuthorKind says what wrote it: a person, an agent, another system, or someone
// outside.
func (m Message) AuthorKind() string {
	switch {
	case m.Outsider != "":
		return KindOutside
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

// Signed is how to show its author, whose name is n. An outsider chose their
// name, so it always goes with where it comes from.
func (m Message) Signed(n room.Named) room.Named {
	if m.Outsider != "" {
		return room.Named{Name: m.Outsider + " · " + m.Source}
	}
	if m.Notice() {
		return room.Named{Name: m.Source}
	}
	return n
}

// By reports whether who wrote it.
func (m Message) By(who room.Participant) bool { return m.Author.Participant == who && !m.Notice() }

// Reaches reports whether the rule that the owner of a gave it in the channel
// brings it m, which replies to root. What an agent writes never does: two
// agents that hear everything would answer each other without end. Neither does
// what one of the team already answered from another program, or what came only
// to be read.
func (m Message) Reaches(a room.Member, root Message) bool {
	switch {
	case !m.Author.Workspace.IsZero(), m.Ours, m.Quiet:
		return false
	case a.Hears == room.HearsAll:
		return true
	}
	return a.Hears == room.HearsNotices && (m.Notice() || root.Notice())
}

// GoesOn reports whether m goes on with the bots that take part in its thread:
// a person wrote it, and to nobody in particular.
func (m Message) GoesOn() bool {
	written := !m.Notice() || m.Outsider != "" && !m.Ours
	return !m.Thread.IsZero() && m.Author.Workspace.IsZero() && written && !m.Quiet && len(m.Mentions) == 0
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
	// What went outside cannot be changed there.
	if wrote && m.Delivery == "" && a.Can(room.ActionPost) {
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
	Talk    *Talk // of a message with replies, for a person
}

// MaxTalkAuthors is how many of those who replied a Talk has.
const MaxTalkAuthors = 3

// Talk sums up the thread of a message for one person.
type Talk struct {
	Authors []Reply // the last reply of each of the last to write, from the newest
	Unread  int
}

// Reply is a message of a thread and its author.
type Reply struct {
	Message
	By room.Named
}

// ThreadSum is what a repository knows of a thread, for one reader. Last has
// the last reply of each of the last to write, from the newest.
type ThreadSum struct {
	Root   identity.MessageID
	Last   []identity.MessageID
	Unread int
}

// ActivityKind is why something is in the activity of a person.
type ActivityKind string

// What the activity of a person has.
const (
	ActivityMention ActivityKind = "mention" // a message that calls them
	ActivityThread  ActivityKind = "thread"  // the message that began a thread of theirs
)

// ParseActivityKind reads one; empty is every kind.
func ParseActivityKind(raw string) (ActivityKind, error) {
	switch k := ActivityKind(raw); k {
	case "", ActivityMention, ActivityThread:
		return k, nil
	}
	return "", errx.Validation("kind must be mention or thread").WithDetail("field", "kind")
}

// Activity is something said that is for a person.
type Activity struct {
	Kind    ActivityKind
	Message Message
	Unread  bool // of a mention; what is new in a thread is in its ThreadSum
}

// ActivityView is an Activity as that person sees it.
type ActivityView struct {
	Kind ActivityKind
	View
	Unread bool
}

// ActivityPage is a page of the activity of a person.
type ActivityPage struct {
	Items []ActivityView
	More  bool
}

// Read is the input to say how far someone has read: in a thread or, without
// one, outside of them.
type Read struct {
	Seq    int64
	Thread identity.MessageID
}

// Validate checks the input.
func (r Read) Validate() error {
	if r.Seq < 0 {
		return errx.Validation("seq must not be negative").WithDetail("field", "seq")
	}
	return nil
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
	// Outsider, OutsiderID, Via, Ours, Quiet, Wait and Outside are too. Outside is only
	// of a message that begins a thread: a reply has the one of its thread.
	Outsider   string
	OutsiderID string
	Via        identity.NoticeSourceID
	Ours       bool
	Quiet      bool
	Wait       int
	Outside    string
	// Steer is the one of the message.
	Steer bool
	// ToOutside sends it to whoever is outside in its thread. Without it nothing
	// leaves Ahoy.
	ToOutside bool
}

// Outsider is someone outside of Ahoy who wrote in a thread.
type Outsider struct {
	Via  identity.NoticeSourceID
	ID   string
	Name string
}

// NobodyOutside is the answer to sending outside from any other thread.
func NobodyOutside() error {
	return errx.Validation("nobody outside of Ahoy is in this conversation").WithDetail("field", "outside")
}

// Answer is what a message of an agent answers.
type Answer struct {
	To     Message            // of someone other than its owner
	Thread identity.MessageID // where the answer goes; zero outside a thread
	Said   bool               // it was posted already, with the same key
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
	if p.ToOutside && p.Thread.IsZero() {
		return NobodyOutside()
	}
	return ValidateBody(p.Body)
}

// Delivered is the input to say what became of a message sent outside.
type Delivered struct {
	State Delivery
	Error string
}

// Validate checks the input.
func (d Delivered) Validate() error {
	switch {
	case d.State != DeliverySent && d.State != DeliveryFailed:
		return errx.Validation("state is sent or failed").WithDetail("field", "state")
	case d.State == DeliverySent && d.Error != "":
		return errx.Validation("a message that was sent has no error").WithDetail("field", "error")
	case d.State == DeliveryFailed && strings.TrimSpace(d.Error) == "":
		return errx.Validation("say in error why it failed: people see it beside the message").WithDetail("field", "error")
	case len([]rune(d.Error)) > MaxDeliveryError:
		return errx.Validation("error has at most 300 characters").WithDetail("field", "error")
	}
	return nil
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
	Files  bool               // only the ones with files; without a Thread, those of every thread too
	Before int64
	Limit  int
}

// Membership is a room someone is in, and since when.
type Membership struct {
	Room  identity.RoomID
	Since time.Time
	// OnlyPeople leaves out what agents say there. It is between two agents,
	// whose threads are read with the rest.
	OnlyPeople bool
	// Direct says that every thread there is of whoever is in it. In a channel
	// one is theirs if they or an agent of theirs wrote in it or were called, or
	// if another system began it, which speaks to everyone.
	Direct bool
}

// Unread is what someone has not read in a room.
type Unread struct {
	Room     identity.RoomID
	Messages int // outside of threads
	Mentions int // of the person, among Messages; none in a direct message, where all is for them
	Threads  int // replies in threads of theirs
}
