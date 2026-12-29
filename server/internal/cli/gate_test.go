package cli

import (
	"net/netip"
	"slices"
	"strings"
	"testing"
)

func TestOpenings(t *testing.T) {
	got, err := openings("10.0.0.5:5432, 10.1.2.3/16 192.168.1.9")
	want := []opening{{netip.MustParsePrefix("10.0.0.5/32"), 5432}, {netip.MustParsePrefix("10.1.0.0/16"), 0}, {netip.MustParsePrefix("192.168.1.9/32"), 0}}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("got %v, %v", got, err)
	}
	if got, err := openings(" "); err != nil || got != nil {
		t.Errorf("got %v, %v", got, err)
	}
	for _, bad := range []string{"db.internal", "10.0.0.5:x", "fd00::1", "10.0.0.5 -j ACCEPT"} {
		if _, err := openings(bad); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
}

func TestWhatIsOpenGoesBeforeWhatIsClosed(t *testing.T) {
	rules := gateRules([]opening{{netip.MustParsePrefix("10.0.0.5/32"), 443}}, []netip.Addr{netip.MustParseAddr("8.8.4.4")})
	at := func(line string) int {
		t.Helper()
		i := strings.Index(rules, line+"\n")
		if i < 0 {
			t.Fatalf("there is no %q in\n%s", line, rules)
		}
		return i
	}
	const closed = " -j REJECT --reject-with icmp-admin-prohibited"
	open, private, own, rest := at("-A OUTPUT -d 10.0.0.5/32 -p tcp --dport 443 -j ACCEPT"), at("-A OUTPUT -d 10.0.0.0/8"+closed), at("-A OUTPUT -d 8.8.4.4/32"+closed), at("-A OUTPUT -j ACCEPT")
	if open > private || private > rest || own > rest || at("-A OUTPUT -d 169.254.0.0/16"+closed) > rest || !strings.Contains(rules, ":OUTPUT DROP") {
		t.Errorf("in another order:\n%s", rules)
	}
	if len(notInternet) != 10 {
		t.Error("the list was changed")
	}
}

func TestOwnAddresses(t *testing.T) {
	raw := "1: lo    inet 127.0.0.1/8 scope host lo\\  valid_lft forever\n2: eth0    inet 203.0.113.7/24 brd 203.0.113.255 scope global eth0\n"
	if got := ownAddresses(raw); !slices.Equal(got, []netip.Addr{netip.MustParseAddr("203.0.113.7")}) {
		t.Errorf("got %v", got)
	}
}
