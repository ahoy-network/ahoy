package push_test

import (
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/push"
	"github.com/ahoy-network/ahoy/server/internal/push/pushtest"
)

func TestAnAddressIsOfAKnownService(t *testing.T) {
	for endpoint, ok := range map[string]bool{
		"https://fcm.googleapis.com/fcm/send/abc":                 true,
		"https://web.push.apple.com/abc":                          true,
		"https://updates.push.services.mozilla.com/wpush/v2/abc":  true,
		"https://wns2-by3p.notify.windows.com/w/?token=abc":       true,
		"http://fcm.googleapis.com/fcm/send/abc":                  false,
		"https://fcm.googleapis.com:8443/abc":                     false,
		"https://user@fcm.googleapis.com/abc":                     false,
		"https://fcm.googleapis.com.evil.test/abc":                false,
		"https://evilpush.apple.com/abc":                          false,
		"https://127.0.0.1/abc":                                   false,
		"https://iamkit:8080/abc":                                 false,
		"https://fcm.googleapis.com@127.0.0.1/":                   false,
		"":                                                        false,
		"https://fcm.googleapis.com/" + strings.Repeat("a", 3000): false,
	} {
		a := pushtest.Address("x")
		a.Endpoint = endpoint
		if err := a.Validate(); (err == nil) != ok {
			t.Errorf("%.60s: %v", endpoint, err)
		}
	}
	for name, change := range map[string]func(*push.Register){
		"no name":   func(r *push.Register) { r.Name = " " },
		"long name": func(r *push.Register) { r.Name = strings.Repeat("a", 81) },
		"no key":    func(r *push.Register) { r.P256dh = "" },
		"not a key": func(r *push.Register) { r.P256dh = strings.Repeat("A", 87) },
		"no auth":   func(r *push.Register) { r.Auth = "" },
		"bad auth":  func(r *push.Register) { r.Auth = "???" },
	} {
		r := push.Register{Name: "iPhone", Address: pushtest.Address("x")}
		if err := r.Validate(); err != nil {
			t.Fatal(err)
		}
		change(&r)
		if r.Validate() == nil {
			t.Errorf("%s was taken", name)
		}
	}
}

func TestANoticeIsTriedForAnHour(t *testing.T) {
	now := time.Now()
	n := push.Notice{CreatedAt: now}
	at, tries := now, 0
	for ; ; tries++ {
		n.Attempts++
		next, worth := n.Again(at)
		if !worth {
			break
		}
		if !next.After(at) {
			t.Fatal("it does not wait")
		}
		at = next
	}
	if at.Sub(now) > push.Lasts || tries < 6 || tries > 15 {
		t.Fatalf("%d tries in %v", tries, at.Sub(now))
	}
}
