package notice

import (
	"strconv"
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
)

// Kind is how a source speaks to Ahoy.
type Kind string

// Kinds.
const (
	// KindHook has an address, where anything can be posted.
	KindHook Kind = "hook"
	// KindApp is a program that shows a key. It says who wrote each message, and
	// takes what is sent to them.
	KindApp Kind = "app"
)

func (k Kind) prefix() string {
	if k == KindApp {
		return "ahc_"
	}
	return SecretPrefix
}

const (
	// AppPerMinute is how many messages an app may bring, and ThreadPerMinute how
	// many of them in one thread, so that one person does not use up the rest.
	AppPerMinute    = 300
	ThreadPerMinute = 30
	// TakenFor is how long an app has to say what became of what it took. Then
	// it is given again, under the same id.
	TakenFor = 2 * time.Minute
	// AtOnce is how much an app is given at a time.
	AtOnce = 20
	// MaxWait is the most seconds that an app may ask a bot to wait for the rest
	// of what someone writes.
	MaxWait = 15
)

// Incoming is a message that an app brings.
type Incoming struct {
	ID     string // of the app: with the same one again, nothing new is posted
	Thread string // the name of the conversation; empty for one of its own
	Title  string // what the conversation is called
	From   string // the name of who wrote it outside; empty for the app itself
	FromID string // what tells them from others, in the app
	Ours   bool   // who wrote it is of the team, from another program
	Quiet  bool   // to be read, and to wake no agent
	Wait   int    // the seconds in which whoever wrote it may write the rest
	Text   string
	Files  []identity.FileID // uploaded by the app
}

// Tidy returns it with its names in one line. What someone outside wrote on its
// own is a conversation called as its id, so that they can be answered.
func (i Incoming) Tidy() Incoming {
	i.ID, i.Thread, i.Title, i.From, i.FromID = word(i.ID), word(i.Thread), word(i.Title), word(i.From), word(i.FromID)
	if i.From != "" && i.Thread == "" {
		i.Thread = i.ID
	}
	i.Text = cut(message.Clean(strings.ReplaceAll(i.Text, "\x00", "")), message.MaxBodyLen)
	return i
}

// Validate checks the input.
func (i Incoming) Validate() error {
	i = i.Tidy()
	for _, x := range []struct {
		field, value string
		most         int
	}{{"id", i.ID, MaxWordLen}, {"thread", i.Thread, MaxWordLen}, {"title", i.Title, MaxWordLen}, {"from", i.From, MaxNameLen}, {"from", i.FromID, MaxWordLen}} {
		if len([]rune(x.value)) > x.most {
			return errx.Validation(x.field+" is too long").WithDetail("field", x.field).WithDetail("max", x.most)
		}
	}
	switch {
	case i.ID == "":
		return errx.Validation("id is required: send the same one again to repeat a message without posting it twice").WithDetail("field", "id")
	case (i.From == "") != (i.FromID == ""):
		return errx.Validation("from needs an id and a name: the id tells them from anyone else, and the name is what people see").WithDetail("field", "from")
	case i.Wait < 0 || i.Wait > MaxWait:
		return errx.Validation("wait goes from 0 to "+strconv.Itoa(MaxWait)+" seconds").WithDetail("field", "wait")
	case i.Ours && i.From == "":
		return errx.Validation("say in from who of the team wrote it").WithDetail("field", "from")
	}
	return message.Post{Body: i.Text, Files: i.Files}.Validate()
}

// Outside is who is at the other end of the thread it begins; empty when nobody
// can be answered.
func (i Incoming) Outside() string {
	switch {
	case i.From == "" || i.Thread == "":
		return ""
	case i.Title != "":
		return i.Title
	case i.Ours:
		return i.Thread
	}
	return i.From
}

// Outbound is a message that an app has to send, as it is kept: only where.
type Outbound struct {
	Tenant   identity.TenantID
	Source   identity.NoticeSourceID
	Message  identity.MessageID
	Thread   string
	Position int64 // of the message in its room
}

// Outgoing is a message that an app has to send, with what it says.
type Outgoing struct {
	ID     identity.MessageID
	Thread string
	Text   string
	Files  []file.Info
	By     string // the name of who wrote it
}

// Work is what an app has to do: messages to send, and what agents ask it.
type Work struct {
	Messages []Outgoing
	Calls    []Requested
}

// ErrInvalidKey is the answer to a key that is malformed, unknown or removed.
func ErrInvalidKey() error { return errx.Unauthorized("the key of this connector is not valid") }

// ErrNoMessage is for a message that was never for the app to send.
func ErrNoMessage() error { return errx.NotFound("message not found") }

// ErrNobody is for an app whose messages nobody lets in now. They are not lost:
// it keeps trying, and who manages the channel sees it.
func ErrNobody() error {
	err := errx.External("whoever connected this can no longer write in the channel; someone who manages it has to take charge of the connector")
	err.Code, err.HTTPStatus = "NOBODY_IN_CHARGE", 503
	return err
}
