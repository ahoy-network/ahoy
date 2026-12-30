package noticesvc_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/notice"
)

func github(key, event, delivery, body string) notice.Send {
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(body))
	return notice.Send{Body: []byte(body), Headers: map[string]string{
		"x-github-event": event, "x-github-delivery": delivery, "x-hub-signature-256": "sha256=" + hex.EncodeToString(mac.Sum(nil)),
	}}
}

func issue(number int, action string) string {
	return fmt.Sprintf(`{"action":%q,"sender":{"login":"ann"},"repository":{"full_name":"a/b"},"issue":{"number":%d,"title":"It breaks @bob","html_url":"https://github.com/a/b/issues/%d"}}`, action, number, number)
}

func TestARecipeReadsWhatAServiceSends(t *testing.T) {
	w := newWorld(t)
	made, err := w.svc.Create(ctx, w.tenant, w.ann, w.room, notice.Create{Name: "GitHub", Recipe: notice.Written{Known: "github"}, Events: []string{"issue_closed", "issue_opened"}})
	w.ok(err)
	if made.SignKey == "" || !slices.Equal(made.Source.Events, []string{"issue_opened", "issue_closed"}) {
		t.Fatalf("got %+v", made)
	}
	send := func(want string, in notice.Send) {
		t.Helper()
		if got := code(w.svc.Receive(ctx, made.Secret, in)); got != want {
			t.Errorf("%s: %q, want %q", in.Headers["x-github-event"], got, want)
		}
	}
	key := made.SignKey
	send("AUTHORIZATION", github("another", "issues", "1", issue(1, "opened")))
	send("AUTHORIZATION", notice.Send{Body: []byte(`{"text":"hi"}`)})
	send("", github(key, "ping", "2", `{"zen":"x"}`))
	send("", github(key, "issues", "3", issue(1, "opened")))
	send("", github(key, "issues", "3", issue(1, "opened"))) // it is delivered again
	send("", github(key, "issues", "4", issue(1, "closed")))
	send("", github(key, "issues", "5", issue(2, "opened")))
	send("", github(key, "issue_comment", "6", `{"action":"created"}`)) // not chosen
	said := w.said()
	if len(said) != 2 {
		t.Fatalf("got %+v", said)
	}
	first := said[0]
	if want := "**a/b#1 It breaks @bob**\n**ann** opened it\nhttps://github.com/a/b/issues/1"; first.Body != want || first.Source != "GitHub" || len(first.Mentions) != 0 {
		t.Errorf("got %q %+v", first.Body, first.Mentions)
	}
	if in := w.replies(first.ID); len(in) != 1 || !strings.HasPrefix(in[0].Body, "**ann** closed it") {
		t.Errorf("in its thread: %+v", in)
	}

	// What is not posted does not use up the minute.
	w.now = w.now.Add(time.Hour)
	for i := range notice.PerMinute + 5 {
		send("", github(key, "push", fmt.Sprint("p", i), `{"ref":"x"}`))
	}
	send("", github(key, "issues", "7", issue(3, "opened")))
}

func TestChangingARecipe(t *testing.T) {
	w := newWorld(t)
	own := func(events string) string {
		return "version: 1\nname: Shop\nsignature: {header: X-Sum, key: theirs}\nevents:\n" + events
	}
	const paid, sent = "  - {id: paid, name: Paid, text: 'paid {n}'}\n", "  - {id: sent, name: Sent, text: 'sent {n}'}\n"
	made, err := w.svc.Create(ctx, w.tenant, w.ann, w.room, notice.Create{Name: "Shop", Recipe: notice.Written{Own: own(paid + sent)}})
	w.ok(err)
	if made.SignKey != "" || made.Source.SignKey != "" {
		t.Errorf("the service makes the key: %+v", made)
	}
	send := func() error {
		mac := hmac.New(sha256.New, []byte("theirs"))
		mac.Write([]byte(`{"n":1}`))
		return w.svc.Receive(ctx, made.Secret, notice.Send{Body: []byte(`{"n":1}`), Headers: map[string]string{"x-sum": hex.EncodeToString(mac.Sum(nil))}})
	}
	if got := code(send()); got != "AUTHORIZATION" {
		t.Errorf("without a key nothing gets in: %q", got)
	}
	change := func(c notice.Change) string {
		return code(w.svc.Change(ctx, w.tenant, w.ann, w.room, made.Source.ID, c))
	}
	key, blank, onlySent, broken := "theirs", " ", own(sent), "version: 1"
	for name, got := range map[string]string{
		"nothing":                 change(notice.Change{}),
		"an event it has not":     change(notice.Change{Events: &[]string{"other"}}),
		"no event":                change(notice.Change{Events: &[]string{}}),
		"an empty key":            change(notice.Change{SignKey: &blank}),
		"a recipe that is broken": change(notice.Change{Own: &broken}),
	} {
		if got != "VALIDATION" {
			t.Errorf("%s: %q", name, got)
		}
	}
	if got := code(w.svc.Change(ctx, w.tenant, w.bob, w.room, made.Source.ID, notice.Change{SignKey: &key})); got == "" {
		t.Error("only who manages the channel may")
	}
	if got := change(notice.Change{SignKey: &key, Own: &onlySent}); got != "" {
		t.Fatal(got)
	}
	w.ok(send())
	if said := w.said(); len(said) != 1 || said[0].Body != "sent 1" {
		t.Errorf("got %+v", said)
	}
	hook := w.source("CI")
	if got := code(w.svc.Change(ctx, w.tenant, w.ann, w.room, hook.Source.ID, notice.Change{SignKey: &key})); got != "VALIDATION" {
		t.Errorf("without a recipe: %q", got)
	}
	for name, c := range map[string]notice.Create{
		"for an app":  {Name: "x", Kind: notice.KindApp, Recipe: notice.Written{Known: "github"}},
		"nobody's":    {Name: "x", Recipe: notice.Written{Known: "nope"}},
		"two of them": {Name: "x", Recipe: notice.Written{Known: "github", Own: onlySent}},
	} {
		if _, err := w.svc.Create(ctx, w.tenant, w.ann, w.room, c); code(err) != "VALIDATION" {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestTryingARecipePostsNothing(t *testing.T) {
	w := newWorld(t)
	try := notice.Try{Recipe: notice.Written{Known: "github"}, Body: []byte(issue(1, "opened")), Headers: map[string]string{"x-github-event": "issues"}}
	got, err := w.svc.Try(ctx, w.tenant, w.ann, w.room, try)
	w.ok(err)
	if !got.Is || got.Told.Event.ID != "issue_opened" || got.Told.Said.Thread != "a/b#1" || len(w.said()) != 0 {
		t.Errorf("got %+v", got)
	}
	try.Headers = nil
	if got, err = w.svc.Try(ctx, w.tenant, w.ann, w.room, try); err != nil || got.Is {
		t.Errorf("no event of it: %+v %v", got, err)
	}
	if _, err := w.svc.Try(ctx, w.tenant, w.bob, w.room, try); err == nil {
		t.Error("only who manages the channel may")
	}
}
