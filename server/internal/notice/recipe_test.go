package notice_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/notice"
)

func known(t *testing.T, id string) notice.Recipe {
	t.Helper()
	r, err := notice.Written{Known: id}.Recipe()
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func every(r notice.Recipe) []string {
	out := []string{}
	for _, e := range r.Events {
		out = append(out, e.ID)
	}
	return out
}

// The files are what GitHub sends, from github.com/octokit/webhooks, with only
// the fields that the recipe looks at.
func TestWhatGitHubSends(t *testing.T) {
	r := known(t, "github")
	read := func(file, event string, change ...string) (notice.Told, bool) {
		t.Helper()
		raw, err := os.ReadFile("testdata/github/" + file + ".json")
		if err != nil {
			t.Fatal(err)
		}
		body := strings.NewReplacer(change...).Replace(string(raw))
		got, is, err := r.Read(notice.Send{Body: []byte(body), Headers: map[string]string{"x-github-event": event, "x-github-delivery": "d-1"}}, every(r))
		if err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		return got, is
	}
	const pull, issue = "Codertocat/Hello-World#2", "Codertocat/Hello-World#1"
	for _, x := range []struct {
		file, event  string
		change       []string
		want, thread string
		text         string
	}{
		{"pull_request.opened", "pull_request", nil, "pull_request_opened", pull,
			"**Codertocat** asks to merge `changes` into `master`\nhttps://github.com/Codertocat/Hello-World/pull/2\n\nThis is a pretty simple change that we need to pull into master."},
		{"pull_request.ready_for_review", "pull_request", nil, "pull_request_opened", pull, "**Codertocat** asks to merge"},
		{"pull_request.opened", "pull_request", []string{`"draft": false`, `"draft": true`}, "", "", ""},
		{"pull_request.closed", "pull_request", nil, "pull_request_closed", pull, "**Codertocat** closed it without merging\nhttps://github.com/Codertocat/Hello-World/pull/2"},
		{"pull_request.closed", "pull_request", []string{`"merged": false`, `"merged": true`}, "pull_request_merged", pull, "**Codertocat** merged it into `master`"},
		{"pull_request_review.submitted", "pull_request_review", nil, "", "", ""}, // it only comments
		{"pull_request_review.submitted", "pull_request_review", []string{`"commented"`, `"approved"`}, "review_approved", pull,
			"**Codertocat** approved it\nhttps://github.com/Codertocat/Hello-World/pull/2#pullrequestreview-237895671"},
		{"pull_request_review.submitted", "pull_request_review", []string{`"commented"`, `"changes_requested"`}, "review_changes", pull, "**Codertocat** asked for changes"},
		{"pull_request_review_comment.created", "pull_request_review_comment", nil, "code_comment", pull, "**Codertocat** commented on `README.md`"},
		{"issue_comment.created", "issue_comment", nil, "comment", issue, "**Codertocat** commented\nhttps://github.com/Codertocat/Hello-World/issues/1#issuecomment-492700400\n\nYou are totally right! I'll get this fixed right away."},
		{"issues.opened", "issues", nil, "issue_opened", issue, "**Codertocat** opened it"},
		{"issues.reopened", "issues", nil, "issue_opened", issue, "**Codertocat** opened it"},
		{"issues.opened", "issues", []string{`"opened"`, `"closed"`}, "issue_closed", issue, "**Codertocat** closed it"},
		{"release.published", "release", nil, "release", "Codertocat/Hello-World release 0.0.1", "**Codertocat** published it\nhttps://github.com/Codertocat/Hello-World/releases/tag/0.0.1"},
		{"workflow_run.completed", "workflow_run", nil, "", "", ""}, // it went well
		{"workflow_run.completed", "workflow_run", []string{`"success"`, `"failure"`}, "checks_failed", "octo-org/octo-repo run 289782451",
			"It failed in `master`: ci(action): update actions/setup-node digest to 8c91899"},
		{"push", "push", nil, "", "", ""}, // a tag that is deleted
		{"ping", "ping", nil, "", "", ""},
	} {
		got, is := read(x.file, x.event, x.change...)
		if is != (x.want != "") || got.Event.ID != x.want || got.Said.Thread != x.thread || !strings.HasPrefix(got.Text, x.text) {
			t.Errorf("%s %v: %v %+v %q", x.file, x.change, got.Event.ID, got.Said, got.Text)
		}
		if is && got.Said.ID != "d-1" {
			t.Errorf("%s: id %q", x.file, got.Said.ID)
		}
	}
	if got, _ := read("pull_request.opened", "pull_request"); got.Said.Title != "Codertocat/Hello-World#2 Update the README with new information." {
		t.Errorf("title %q", got.Said.Title)
	}
	if usual := r.Usual(); slices.Contains(usual, "push") || !slices.Contains(usual, "comment") {
		t.Errorf("usual: %v", usual)
	}
}

func TestSignatures(t *testing.T) {
	r := known(t, "github")
	// The example of docs.github.com/webhooks/using-webhooks/validating-webhook-deliveries.
	const key, body, sum = "It's a Secret to Everybody", "Hello, World!", "757107ea0eb2509fc211221cce984b8a37570b6d7586c22c46f4379c8b043e17"
	send := func(header string) notice.Send {
		return notice.Send{Body: []byte(body), Headers: map[string]string{"x-hub-signature-256": header}}
	}
	if !r.Signed(key, send("sha256="+sum)) {
		t.Error("the one of the documentation is not taken")
	}
	for name, ok := range map[string]bool{
		"another key":  r.Signed("another", send("sha256="+sum)),
		"no key":       r.Signed("", send("sha256="+sum)),
		"no prefix":    r.Signed(key, send(sum)),
		"not hex":      r.Signed(key, send("sha256=zz")),
		"nothing":      r.Signed(key, send("")),
		"another body": r.Signed(key, notice.Send{Body: []byte("x"), Headers: send("sha256=" + sum).Headers}),
	} {
		if ok {
			t.Errorf("%s was taken", name)
		}
	}
	r.Signature = &notice.Signature{Header: "X-Shop-Hmac", Encoding: "base64"}
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(body))
	if !r.Signed(key, notice.Send{Body: []byte(body), Headers: map[string]string{"x-shop-hmac": base64.StdEncoding.EncodeToString(mac.Sum(nil))}}) {
		t.Error("base64 is not taken")
	}
	made, err := notice.SignKey()
	if raw, bad := hex.DecodeString(made); err != nil || bad != nil || len(raw) != 32 {
		t.Errorf("made %q %v", made, err)
	}
}

const shop = `
version: 1
name: Shop
id: "{id}"
events:
  - id: order
    name: An order
    when: {type: order, paid: true}
    thread: "order {order.number}"
    title: "Order {order.number}"
    text: |
      {order.items.0.name} for {order.who}
      Note: {order.note}

      {order.note}
      Total: {order.total}
  - id: anything
    name: Anything
    optional: true
    text: "{type} {headers.X-From}"
`

func TestHowARecipePlacesValues(t *testing.T) {
	r, err := notice.ParseRecipe(shop)
	if err != nil {
		t.Fatal(err)
	}
	read := func(body string, chosen ...string) (string, notice.Said) {
		t.Helper()
		got, _, err := r.Read(notice.Send{Body: []byte(body), Headers: map[string]string{"x-from": "web"}}, chosen)
		if err != nil {
			t.Fatal(err)
		}
		return got.Text, got.Said
	}
	const all = `{"id":7,"type":"order","paid":true,"order":{"number":12345678901234567890,"who":"Ana\n@channel","items":[{"name":"Shoes"}],"note":"one\n{order.who}","total":10.50}}`
	text, said := read(all, "order")
	if want := "Shoes for Ana @channel\nNote: one {order.who}\n\none\n{order.who}\nTotal: 10.50"; text != want {
		t.Errorf("got %q, want %q", text, want)
	}
	if said != (notice.Said{ID: "7", Thread: "order 12345678901234567890", Title: "Order 12345678901234567890"}) {
		t.Errorf("said %+v", said)
	}
	text, said = read(`{"type":"order","paid":true,"order":{"items":[],"who":"Ana","note":" ","total":null}}`, "order")
	if text != "for Ana" || said != (notice.Said{}) {
		t.Errorf("without some values: %q %+v", text, said)
	}
	if text, _ = read(all, "anything", "order"); !strings.HasPrefix(text, "Shoes") {
		t.Errorf("the first of the recipe: %q", text)
	}
	if text, _ = read(all, "anything"); text != "order web" {
		t.Errorf("only what was chosen: %q", text)
	}
	if text, _ = read(`{"type":"order","paid":"no"}`, "order"); text != "" {
		t.Errorf("one that is not it: %q", text)
	}
	long := strings.Repeat("ñ", 5000)
	text, said = read(`{"type":"order","paid":true,"order":{"number":"`+long+`","who":"`+long+`","note":"`+long+`","items":[]}}`, "order")
	if n := len([]rune(text)); n > 2500 || len([]rune(said.Thread)) != notice.MaxWordLen || len([]rune(said.Title)) > notice.MaxWordLen {
		t.Errorf("too long: %d %d", n, len([]rune(said.Thread)))
	}
	for _, body := range []string{"", "x", "{} {}"} {
		if _, _, err := r.Read(notice.Send{Body: []byte(body)}, []string{"order"}); err == nil {
			t.Errorf("%q was taken", body)
		}
	}
	r.Form = "payload"
	form := notice.Send{Body: []byte("payload=" + url.QueryEscape(all)), Headers: map[string]string{"content-type": "application/x-www-form-urlencoded; charset=utf-8"}}
	if got, is, err := r.Read(form, []string{"order"}); err != nil || !is || !strings.HasPrefix(got.Text, "Shoes") {
		t.Errorf("as a form: %+v %v", got, err)
	}
}

// People copy the one of the guide.
func TestTheRecipeOfTheGuide(t *testing.T) {
	raw, err := os.ReadFile("../../../docs/integrations/recipes.md")
	if err != nil {
		t.Fatal(err)
	}
	block := func(kind string) string {
		_, rest, _ := strings.Cut(string(raw), "```"+kind+"\n")
		out, _, _ := strings.Cut(rest, "```")
		return out
	}
	r, err := notice.ParseRecipe(block("yaml"))
	if err != nil {
		t.Fatal(err)
	}
	got, is, err := r.Read(notice.Send{Body: []byte(block("json"))}, r.Usual())
	if err != nil || !is || got.Text != "**Ana** paid 35.00\n\nLeave it at the door" || got.Said != (notice.Said{ID: "evt_81", Thread: "order 1042", Title: "Order 1042"}) {
		t.Errorf("got %+v %v", got, err)
	}
}

func TestWhatIsWrongWithARecipe(t *testing.T) {
	if len(notice.KnownRecipes()) == 0 {
		t.Error("Ahoy brings none")
	}
	event := func(fields string) string { return "{version: 1, name: x, events: [{id: a, name: A, " + fields + "}]}" }
	for recipe, want := range map[string]string{
		"":                            "it is empty",
		"{version: 2}":                "version must be 1",
		"{version: 1}":                "name must have",
		"{version: 1, name: x}":       "between 1 and 50 events",
		"{version: 1, name: x, y: 1}": `there is no field "y" here`,
		"{version: 1, name: x, events: [{id: A}]}":                                 "event 1: id must start",
		event("text: ''"):                                                          "event a: text is what is said",
		event("text: '{a b}'"):                                                     "{a b} is not where a value is",
		event("text: 'a } b'"):                                                     "on its own",
		event("text: '{{x}}'"):                                                     "on its own",
		event("text: x, when: {a: {b: 1}}"):                                        "in when, write a value",
		event("text: x, when: {a: null}"):                                          "what it has to be",
		event("text: x, when: {a: []}"):                                            "what it has to be",
		event("text: x, title: \"a\\nb\""):                                         "in one line",
		"{version: 1, name: x, signature: {header: 'a b'}}":                        "between 1 and 50 events",
		"{version: 1, name: x, id: '{}', events: [{id: a, name: A, text: x}]}":     "{} is not where a value is",
		"{version: 1, name: x, events: [{id: a, name: A, text: x}, {id: a}]}":      "there are two with that id",
		"{version: 1, name: x, signature: {header: ''}, events: [{id: a}]}":        "signature: header",
		"{version: 1, name: x, signature: {header: a, key: b}, events: [{id: a}]}": "signature: key is ours",
		"name: " + strings.Repeat("x", notice.MaxRecipeBytes):                      "64 KB",
	} {
		if _, err := notice.ParseRecipe(recipe); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%.80s: %v, want %q", recipe, err, want)
		}
	}
}
