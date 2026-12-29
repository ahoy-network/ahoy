package inbox_test

import (
	"slices"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/inbox"
)

func TestAnEnvironmentTakesWhatNobodyHas(t *testing.T) {
	now := time.Now()
	talk := func(place int, waiting time.Duration) inbox.Conversation {
		return inbox.Conversation{Room: identity.NewRoomID(), Place: place, Since: now.Add(-waiting)}
	}
	const long = time.Hour
	for name, c := range map[string]struct {
		share inbox.Share
		open  []inbox.Conversation
		want  []int // of open
	}{
		"as many as it has room for":           {inbox.Share{Place: 1, Places: 2, AtOnce: 2}, []inbox.Conversation{talk(0, 3), talk(0, 2), talk(0, 1)}, []int{0, 1}},
		"its own count":                        {inbox.Share{Place: 1, Places: 2, AtOnce: 2}, []inbox.Conversation{talk(0, 3), talk(0, 2), talk(1, 1)}, []int{0}},
		"none when it is full":                 {inbox.Share{Place: 1, Places: 2, AtOnce: 1}, []inbox.Conversation{talk(0, 3), talk(1, 1), talk(1, 1)}, nil},
		"of one that is there, never":          {inbox.Share{Place: 1, Places: 2, AtOnce: 2, Alive: []int{1, 2}}, []inbox.Conversation{talk(2, long)}, nil},
		"of one that went a moment ago, no":    {inbox.Share{Place: 1, Places: 2, AtOnce: 2, Alive: []int{1}}, []inbox.Conversation{talk(2, time.Minute)}, nil},
		"of one that does not come back":       {inbox.Share{Place: 1, Places: 2, AtOnce: 2, Alive: []int{1}}, []inbox.Conversation{talk(2, long)}, []int{0}},
		"of one there is no longer":            {inbox.Share{Place: 1, Places: 1, AtOnce: 2, Alive: []int{1}}, []inbox.Conversation{talk(2, 0)}, []int{0}},
		"of one there is no longer, that ends": {inbox.Share{Place: 1, Places: 1, AtOnce: 2, Alive: []int{1, 2}}, []inbox.Conversation{talk(2, 0)}, nil},
	} {
		got := c.share.Takes(c.open, now)
		want := []inbox.Conversation{}
		for _, i := range c.want {
			x := c.open[i]
			x.Place = c.share.Place
			want = append(want, x)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: got %+v", name, got)
		}
	}
	for _, bad := range []inbox.Share{{}, {Place: 2, Places: 1, AtOnce: 1}, {Place: 1, Places: 1}} {
		if bad.Validate() == nil {
			t.Errorf("%+v was taken", bad)
		}
	}
}
