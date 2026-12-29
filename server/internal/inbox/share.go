package inbox

import (
	"slices"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// patience is how long a conversation waits for the environment that remembers
// it, when that one is not there.
const patience = 5 * time.Minute

// Conversation is a thread or a direct message where an agent has something to
// answer.
type Conversation struct {
	Room   identity.RoomID
	Thread identity.MessageID
	Place  int       // the environment that has it; zero for none
	Since  time.Time // of what waits longest
}

// Share is an environment of a bot that asks for its part: its number, from 1,
// of how many, how many conversations it has at once, and which ones are there.
type Share struct {
	Place  int
	Places int
	AtOnce int
	Alive  []int
}

// Validate checks the share.
func (s Share) Validate() error {
	if s.Place < 1 || s.Place > s.Places || s.AtOnce < 1 {
		return errx.Validation("an environment is one of those there are")
	}
	return nil
}

// Takes returns which of the open conversations, the longest waiting first, it
// takes now. Each stays with the environment that has it, which remembers it,
// unless that one is gone.
func (s Share) Takes(open []Conversation, now time.Time) []Conversation {
	room := s.AtOnce
	for _, c := range open {
		if c.Place == s.Place {
			room--
		}
	}
	out := []Conversation{}
	for _, c := range open {
		if len(out) >= room {
			break
		}
		if c.Place == s.Place || !s.free(c, now) {
			continue
		}
		c.Place = s.Place
		out = append(out, c)
	}
	return out
}

func (s Share) free(c Conversation, now time.Time) bool {
	if c.Place == 0 {
		return true
	}
	// One that is ending still answers what it has.
	return !slices.Contains(s.Alive, c.Place) && (c.Place > s.Places || now.Sub(c.Since) >= patience)
}
