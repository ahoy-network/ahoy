package room

import (
	"slices"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Creators says who creates rooms in a team. Whoever administers it always
// does, and a guest never.
type Creators string

// Creators, from the loosest.
const (
	CreatorsEveryone Creators = "everyone"
	CreatorsChosen   Creators = "chosen" // those of Creation.People
	CreatorsAdmins   Creators = "admins"
)

// Valid reports whether c is known.
func (c Creators) Valid() bool {
	return c == CreatorsEveryone || c == CreatorsChosen || c == CreatorsAdmins
}

// Creation is the rule of a team about new rooms.
type Creation struct {
	Who Creators
	// People are the chosen ones. They stay while Who says something else, so
	// that going back to it finds them.
	People []identity.UserID
}

// DefaultCreation is the one of a team that never changed it.
func DefaultCreation() Creation { return Creation{Who: CreatorsEveryone} }

const maxCreators = 500

// Validate checks the input.
func (c Creation) Validate() error {
	switch {
	case !c.Who.Valid():
		return errx.Validation("who must be everyone, chosen or admins").WithDetail("field", "who")
	case len(c.People) > maxCreators:
		return errx.Validation("too many people").WithDetail("field", "people")
	case slices.ContainsFunc(c.People, identity.UserID.IsZero):
		return errx.Validation("people must be ids of people").WithDetail("field", "people")
	}
	return nil
}

// Allows says whether someone who is not a guest creates rooms.
func (c Creation) Allows(user identity.UserID, admin bool) bool {
	return admin || c.Who == CreatorsEveryone || (c.Who == CreatorsChosen && slices.Contains(c.People, user))
}
