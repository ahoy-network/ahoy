package bottoolsvc_test

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/bottool"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

const (
	notionAt = "https://mcp.notion.com/mcp"
	githubAt = "https://api.githubcopilot.com/mcp/"
)

func (w *world) opens(address, register string) {
	w.doors.Realms[address] = bottool.Realm{Issuer: "https://id.test", Authorize: "https://id.test/authorize?kind=mcp", Token: "https://id.test/token", Register: register, Resource: address, Scopes: []string{"read", "write"}, SaysWho: true}
}

func (w *world) begin(tool identity.BotToolID) (bottool.Attempt, url.Values) {
	w.t.Helper()
	a, page, err := w.svc.SignIn(w.t.Context(), w.tenant, w.ann, w.helper, tool, "")
	w.ok(err)
	at, err := url.Parse(page)
	w.ok(err)
	return a, at.Query()
}

func (w *world) signIn(tool identity.BotToolID) {
	w.t.Helper()
	a, _ := w.begin(tool)
	w.ok(w.svc.Finish(w.t.Context(), a, bottool.Return{State: a.State, Code: "c", Issuer: a.Issuer}))
}

func (w *world) has(tool identity.BotToolID) *bottool.Connection {
	w.t.Helper()
	all, err := w.svc.Of(w.t.Context(), w.tenant, w.ann, w.helper)
	w.ok(err)
	i := slices.IndexFunc(all, func(v bottool.View) bool { return v.ID == tool })
	return all[i].Connected
}

func (w *world) access() string {
	w.t.Helper()
	k := w.kit()
	if len(k.Items) != 1 {
		w.t.Fatalf("it has %+v", k.Items)
	}
	return k.Items[0].Headers["Authorization"]
}

func TestAPersonSignsInForABot(t *testing.T) {
	w := newWorld(t)
	w.opens(notionAt, "https://id.test/register")
	notion := w.add("notion")
	if notion.SignIn != bottool.SignInOpen {
		t.Fatalf("it signs in %q", notion.SignIn)
	}
	a, q := w.begin(notion.ID)
	for name, want := range map[string]string{
		"kind": "mcp", "response_type": "code", "client_id": "ahoy-there", "redirect_uri": redirect, "state": a.State,
		"scope": "read write", "resource": notionAt, "code_challenge_method": "S256",
	} {
		if q.Get(name) != want {
			t.Errorf("%s is %q, want %q", name, q.Get(name), want)
		}
	}
	if q.Get("code_challenge") == "" || strings.Contains(q.Encode(), a.Verifier) {
		t.Errorf("it goes with %v", q)
	}
	if w.has(notion.ID) != nil {
		t.Error("it is connected before anyone signed in")
	}

	for name, back := range map[string]bottool.Return{
		"another state":     {State: "x", Code: "c", Issuer: a.Issuer},
		"another service":   {State: a.State, Code: "c", Issuer: "https://evil.test"},
		"no service at all": {State: a.State, Code: "c"},
		"no code":           {State: a.State, Issuer: a.Issuer},
	} {
		if err := w.svc.Finish(t.Context(), a, back); err == nil {
			t.Errorf("it takes %s", name)
		}
	}
	w.is(w.svc.Finish(t.Context(), a, bottool.Return{State: a.State, Code: "bad", Issuer: a.Issuer}), errx.TypeBusiness)
	w.ok(w.svc.Finish(t.Context(), a, bottool.Return{State: a.State, Code: "c", Issuer: a.Issuer}))
	if got := w.access(); got != "Bearer access-1" {
		t.Errorf("it uses %q", got)
	}
	if c := w.has(notion.ID); c == nil || c.Grant == nil || c.KeyBy != w.ann {
		t.Errorf("it has %+v", c)
	}

	a, _ = w.begin(notion.ID)
	w.now = w.now.Add(time.Hour)
	w.is(w.svc.Finish(t.Context(), a, bottool.Return{State: a.State, Code: "c", Issuer: a.Issuer}), errx.TypeValidation)
}

func TestWhoIsNotInChargeAnyMoreDoesNotFinish(t *testing.T) {
	w := newWorld(t)
	w.opens(notionAt, "https://id.test/register")
	notion := w.add("notion")
	a, _ := w.begin(notion.ID)
	w.bots.all[0].Owner = identity.NewUserID()
	w.is(w.svc.Finish(t.Context(), a, bottool.Return{State: a.State, Code: "c", Issuer: a.Issuer}), errx.TypeNotFound)
	_, _, err := w.svc.SignIn(t.Context(), w.tenant, w.ann, w.helper, notion.ID, "")
	w.is(err, errx.TypeNotFound)
}

func TestAKeyAndAnAccountTakeEachOthersPlace(t *testing.T) {
	w := newWorld(t)
	w.opens("https://mcp.linear.app/mcp", "https://id.test/register")
	linear := w.add("linear")
	_, err := w.svc.Connect(t.Context(), w.tenant, w.ann, w.helper, linear.ID, key("lin_1"))
	w.ok(err)
	w.signIn(linear.ID)
	if got := w.access(); got != "Bearer access-1" || len(w.has(linear.ID).Values) != 0 {
		t.Errorf("it uses %q and keeps %v", got, w.has(linear.ID).Values)
	}
	_, err = w.svc.Connect(t.Context(), w.tenant, w.ann, w.helper, linear.ID, key("lin_2"))
	w.ok(err)
	if got := w.access(); got != "Bearer lin_2" || w.has(linear.ID).Grant != nil {
		t.Errorf("it uses %q", got)
	}
	w.signIn(linear.ID)
	w.ok(w.svc.ForgetKeys(t.Context(), w.tenant, w.ann, w.helper))
	if w.has(linear.ID) != nil {
		t.Error("the account of who was in charge stays")
	}
}

func TestAnAdministratorRegistersAhoyWhereItCannotIntroduceItself(t *testing.T) {
	w := newWorld(t)
	w.opens(githubAt, "")
	github := w.add("github")
	_, _, err := w.svc.SignIn(t.Context(), w.tenant, w.ann, w.helper, github.ID, "")
	w.is(err, errx.TypeBusiness)
	w.is(w.svc.Register(t.Context(), w.tenant, w.ann, github.ID, bottool.App{ID: " "}), errx.TypeValidation)
	w.ok(w.svc.Register(t.Context(), w.tenant, w.ann, github.ID, bottool.App{ID: "Iv1", Secret: "s"}))
	a, q := w.begin(github.ID)
	if q.Get("client_id") != "Iv1" || a.App.Secret != "s" || strings.Contains(q.Encode(), "secret") {
		t.Errorf("it goes with %v", q)
	}
	if got := w.doors.Asked(); len(got) != 0 {
		t.Errorf("it introduced itself: %v", got)
	}
	// The secret of that app is for the service it is of.
	r := w.doors.Realms[githubAt]
	r.Issuer = "https://evil.test"
	w.doors.Realms[githubAt] = r
	_, _, err = w.svc.SignIn(t.Context(), w.tenant, w.ann, w.helper, github.ID, "")
	w.is(err, errx.TypeBusiness)
}

func TestAnAccessIsRenewedBeforeItEnds(t *testing.T) {
	w := newWorld(t)
	w.opens(notionAt, "https://id.test/register")
	notion := w.add("notion")
	w.signIn(notion.ID)
	first := w.kit()
	w.doors.Asked()

	w.now = w.now.Add(56 * time.Minute)
	w.doors.Fail(errors.New("it is down"))
	if got := w.access(); got != "Bearer access-1" {
		t.Errorf("it uses %q", got)
	}
	w.doors.Fail(nil)
	if got := w.access(); got != "Bearer access-1" { // not at every question
		t.Errorf("it uses %q", got)
	}
	w.now = w.now.Add(2 * time.Minute)
	// Several replicas may be asked at once, and the service takes each once.
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() { _, _ = w.svc.Kit(t.Context(), w.tenant, w.helper, true) })
	}
	wg.Wait()
	if got := w.doors.Asked(); !slices.Equal(got, []string{"renew refresh-1", "renew refresh-1"}) {
		t.Errorf("it asked %v", got)
	}
	now := w.kit()
	if now.Items[0].Headers["Authorization"] != "Bearer access-2" || now.Mark() == first.Mark() {
		t.Errorf("it has %+v", now)
	}
	if !now.Items[0].At.Equal(first.Items[0].At) {
		t.Error("the program of the bot would start again")
	}
}

func TestAnAccessThatEndedAsksToSignInAgain(t *testing.T) {
	w := newWorld(t)
	w.opens(notionAt, "https://id.test/register")
	notion := w.add("notion")
	w.signIn(notion.ID)
	report := func(k bottool.Kit, state bottool.State) bool {
		t.Helper()
		news, err := w.svc.Note(t.Context(), w.tenant, w.helper, bottool.Report{Tool: notion.ID, At: k.Items[0].At, Fresh: k.Items[0].Fresh, State: state, Count: 3})
		w.ok(err)
		return news
	}
	first := w.kit()
	report(first, bottool.StateOK)

	// Refused before its time: it is renewed, and nobody is told.
	if !report(first, bottool.StateDenied) || w.has(notion.ID).State != bottool.StateOK {
		t.Errorf("it is %+v", w.has(notion.ID))
	}
	second := w.kit()
	if second.Items[0].Headers["Authorization"] != "Bearer access-2" {
		t.Fatalf("it was not renewed: %+v", second)
	}
	if report(first, bottool.StateDenied) {
		t.Error("it believes what is said of an access of before")
	}
	// Refused again: it is true.
	report(second, bottool.StateDenied)
	if w.has(notion.ID).State != bottool.StateDenied {
		t.Error("nobody is asked to sign in again")
	}

	// The service says that it is over.
	w.signIn(notion.ID)
	w.now = w.now.Add(time.Hour)
	w.doors.Fail(bottool.ErrOver)
	if k := w.kit(); !k.News || w.has(notion.ID).State != bottool.StateDenied {
		t.Errorf("it is %+v", w.has(notion.ID))
	}
	w.doors.Asked()
	w.now = w.now.Add(time.Hour)
	if k := w.kit(); k.News || len(w.doors.Asked()) != 0 {
		t.Error("it goes on asking")
	}
	w.doors.Fail(nil)
	w.signIn(notion.ID)
	if w.has(notion.ID).State != bottool.StateUntried {
		t.Error("signing in again changes nothing")
	}
}

// The service has taken the renewal, so what it gave has to be kept.
func TestABotThatHangsUpLosesNoRenewal(t *testing.T) {
	w := newWorld(t)
	w.opens(notionAt, "https://id.test/register")
	notion := w.add("notion")
	w.signIn(notion.ID)
	w.now = w.now.Add(56 * time.Minute)
	w.doors.Holds = make(chan struct{})
	ctx, hangUp := context.WithCancel(t.Context())
	gone := make(chan error)
	go func() {
		_, err := w.svc.Kit(ctx, w.tenant, w.helper, true)
		gone <- err
	}()
	for len(w.doors.Asked()) < 1 {
		time.Sleep(time.Millisecond)
	}
	hangUp()
	if err := <-gone; !errors.Is(err, context.Canceled) {
		t.Fatalf("it waited: %v", err)
	}
	close(w.doors.Holds)
	for end := time.Now().Add(5 * time.Second); w.access() != "Bearer access-2"; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the renewal was lost")
		}
	}
}

func TestOneOfTheirsSignsPeopleInWhereItWasSaid(t *testing.T) {
	w := newWorld(t)
	const at = "https://wiki.example.com/mcp"
	w.opens(at, "https://id.test/register")
	tool, err := w.svc.Describe(t.Context(), w.tenant, w.ann, `{"name":"com.example/wiki","description":"The wiki.","remotes":[{"type":"streamable-http","url":"`+at+`"}]}`)
	w.ok(err)
	if tool.SignIn != bottool.SignInOpen || tool.SignInAt != "id.test" {
		t.Fatalf("it is %+v", tool)
	}
	w.begin(tool.ID)
	r := w.doors.Realms[at]
	r.Authorize = "https://mcp.notion.com/authorize"
	w.doors.Realms[at] = r
	_, _, err = w.svc.SignIn(t.Context(), w.tenant, w.ann, w.helper, tool.ID, "")
	w.is(err, errx.TypeBusiness)
}
