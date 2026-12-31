package person_test

import (
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/person"
)

func TestPresenceFor(t *testing.T) {
	now := time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)
	here := person.Person{HereAt: now.Add(-10 * time.Second)}
	left := person.Person{HereAt: now.Add(-time.Hour)}
	hidden := person.Person{HereAt: now, HidesPresence: true}
	for name, tc := range map[string]struct {
		who, viewer  person.Person
		online, seen bool
	}{
		"here":             {here, left, true, true},
		"left":             {left, here, false, true},
		"never told":       {person.Person{}, here, false, false},
		"hides it":         {hidden, here, false, false},
		"to one who hides": {here, hidden, false, false},
	} {
		if online, seen := tc.who.PresenceFor(tc.viewer, now); online != tc.online || seen.IsZero() == tc.seen {
			t.Errorf("%s: got %v %v", name, online, seen)
		}
	}
}
