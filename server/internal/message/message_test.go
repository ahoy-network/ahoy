package message_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

func TestMentions(t *testing.T) {
	member := func(handle string) room.Profile {
		m := room.Profile{Named: room.Named{Handle: handle}}
		m.User = identity.NewUserID()
		return m
	}
	members := []room.Profile{member("ann"), member("ann/laptop"), member("bob-smith"), member("")}
	for body, want := range map[string][]string{
		"hi @ann":                                {"ann"},
		"@ann/laptop, ship it":                   {"ann/laptop"},
		"@ANN and (@bob-smith)!":                 {"ann", "bob-smith"},
		"@ann @ann @bob-smith":                   {"ann", "bob-smith"},
		"@ann, @bob-smith.":                      {"ann", "bob-smith"},
		"line\n@ann":                             {"ann"},
		"@ann's idea":                            {"ann"},
		"write to ann@acme.test or x@bob-smith":  nil,
		"@nobody here, and @annie is not ann":    nil,
		"https://example.test/@ann is a profile": nil,
		"@ann/desktop is not in the room":        nil,
		"no one":                                 nil,
	} {
		var got []string
		for _, m := range message.MentionsIn(body, members) {
			got = append(got, m.Handle)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %v, want %v", body, got, want)
		}
	}
}

func TestPostValidate(t *testing.T) {
	for name, tc := range map[string]struct {
		input message.Post
		ok    bool
	}{
		"text":       {message.Post{Body: "hi", ClientKey: "a-B_1"}, true},
		"longest":    {message.Post{Body: strings.Repeat("ñ", message.MaxBodyLen)}, true},
		"too long":   {message.Post{Body: strings.Repeat("ñ", message.MaxBodyLen+1)}, false},
		"empty":      {message.Post{}, false},
		"only space": {message.Post{Body: " \n\t"}, false},
		"null":       {message.Post{Body: "a\x00b"}, false},
		"bad key":    {message.Post{Body: "hi", ClientKey: "a b"}, false},
	} {
		if err := tc.input.Validate(); (err == nil) != tc.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}
