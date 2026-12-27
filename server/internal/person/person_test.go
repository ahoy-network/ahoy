package person_test

import (
	"strings"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/person"
)

func TestBaseHandleIsAlwaysValid(t *testing.T) {
	for _, tc := range []struct{ email, name, want string }{
		{"ann@acme.test", "Ann", "ann"},
		{"Ann.Lee+work@acme.test", "", "ann-lee-work"},
		{"", "José Núñez", "jos-n-ez"},
		{"...@acme.test", "Bob", "bob"},
		{"here@acme.test", "Team", "person"}, // both reserved
		{"", "", "person"},
		{strings.Repeat("a", 39) + ".b@acme.test", "", strings.Repeat("a", 39)},
	} {
		got := person.SignIn{Email: tc.email, Name: tc.name}.BaseHandle()
		if got != tc.want {
			t.Errorf("%q/%q: got %q, want %q", tc.email, tc.name, got, tc.want)
		}
		if err := (person.ChangeHandle{Handle: got}).Validate(); err != nil {
			t.Errorf("%q is not a valid handle: %v", got, err)
		}
	}
}

func TestChangeHandleValidate(t *testing.T) {
	for _, bad := range []string{"", "Ann", "-ann", "ann-", "a b", "@ann", "me", "everyone", strings.Repeat("a", 41)} {
		if (person.ChangeHandle{Handle: bad}).Validate() == nil {
			t.Errorf("%q must be refused", bad)
		}
	}
}
