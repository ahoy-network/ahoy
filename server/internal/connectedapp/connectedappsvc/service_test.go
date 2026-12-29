package connectedappsvc_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/connectedapp"
	"github.com/ahoy-network/ahoy/server/internal/connectedapp/adapters/connectedappmem"
	"github.com/ahoy-network/ahoy/server/internal/connectedapp/connectedappsvc"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/platform"
	"github.com/ahoy-network/ahoy/server/internal/txn"
)

const claude = "https://claude.ai/oauth/mcp-oauth-client-metadata"

var ctx = context.Background()

type tokens map[string]connectedapp.Grant

func (v tokens) Verify(_ context.Context, token string) (connectedapp.Grant, error) {
	if token == "unreachable" {
		return connectedapp.Grant{}, errx.External("iamkit does not answer")
	}
	g, ok := v[token]
	if !ok {
		return g, connectedapp.ErrNotConnected()
	}
	return g, nil
}

type tenants map[identity.OrganizationID]identity.TenantID

func (r tenants) Resolve(_ context.Context, o identity.OrganizationID) (platform.Tenant, error) {
	id, ok := r[o]
	if !ok {
		return platform.Tenant{}, errx.NotFound("no such team")
	}
	return platform.Tenant{ID: id}, nil
}

// staff says who left, and remembers who was let use apps.
type staff struct {
	left, enrolled map[identity.UserID]bool
}

func (s staff) HasLeft(_ context.Context, _ identity.TenantID, user identity.UserID) (bool, error) {
	return s.left[user], nil
}

func (s staff) AllowApps(_ context.Context, _ identity.TenantID, user identity.UserID) error {
	s.enrolled[user] = true
	return nil
}

type world struct {
	*connectedappsvc.Service
	events *eventtest.Recorder
	staff  staff
	tokens tokens
	org    identity.OrganizationID
	tenant identity.TenantID
	ann    identity.UserID
	now    time.Time
}

func newWorld() *world {
	w := &world{
		events: &eventtest.Recorder{}, staff: staff{map[identity.UserID]bool{}, map[identity.UserID]bool{}}, tokens: tokens{}, org: identity.NewOrganizationID(), tenant: identity.NewTenantID(), ann: identity.NewUserID(),
		now: time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC),
	}
	w.Service = connectedappsvc.New(connectedappsvc.Deps{
		Repository: connectedappmem.New(), Verifier: w.tokens, Tenants: tenants{w.org: w.tenant}, Members: w.staff, Enrollment: w.staff, Tx: txn.Inline{}, Events: w.events,
	}).WithClock(func() time.Time { return w.now })
	return w
}

func (w *world) signIn(token string) {
	w.tokens[token] = connectedapp.Grant{User: w.ann, Organization: w.org, Client: claude, SignedInAt: w.now}
}

func refused(t *testing.T, err error, want errx.Type) {
	t.Helper()
	var e *errx.Error
	if !errx.As(err, &e) || e.Type != want {
		t.Fatalf("want %s, got %v", want, err)
	}
}

func TestTheFirstUseConnectsTheApp(t *testing.T) {
	w := newWorld()
	w.signIn("one")
	first, err := w.Authenticate(ctx, "one")
	if err != nil || first.Tenant != w.tenant || first.User != w.ann || first.Name != "Claude" {
		t.Fatalf("%+v %v", first, err)
	}
	w.signIn("two") // another chat of the same app, or a renewed token
	if again, err := w.Authenticate(ctx, "two"); err != nil || again.App != first.App {
		t.Fatalf("another app: %+v %v", again, err)
	}
	if got := w.events.Types(); len(got) != 1 || got[0] != connectedapp.EventConnected {
		t.Fatalf("events: %v", got)
	}
}

func TestRequestsThatArriveTogetherConnectOneApp(t *testing.T) {
	w := newWorld()
	w.signIn("one")
	var wg sync.WaitGroup
	ids := make([]identity.ConnectedAppID, 8)
	for i := range ids {
		wg.Go(func() {
			a, err := w.Authenticate(ctx, "one")
			if err != nil {
				t.Error(err)
			}
			ids[i] = a.App
		})
	}
	wg.Wait()
	for _, id := range ids {
		if id != ids[0] {
			t.Fatalf("several apps: %v", ids)
		}
	}
}

func TestWhatIsRefused(t *testing.T) {
	w := newWorld()
	w.tokens["elsewhere"] = connectedapp.Grant{User: w.ann, Organization: identity.NewOrganizationID(), Client: claude}
	w.tokens["nobody"] = connectedapp.Grant{Organization: w.org, Client: claude}
	for _, token := range []string{"", "unknown", "elsewhere", "nobody"} {
		_, err := w.Authenticate(ctx, token)
		refused(t, err, errx.TypeAuthorization)
	}
	_, err := w.Authenticate(ctx, "unreachable")
	refused(t, err, errx.TypeExternal)
	none := connectedappsvc.New(connectedappsvc.Deps{Repository: connectedappmem.New(), Tx: txn.Inline{}, Events: w.events})
	_, err = none.Authenticate(ctx, "one")
	refused(t, err, errx.TypeAuthorization)
	if list, err := w.List(ctx, w.tenant, w.ann); err != nil || len(list) != 0 {
		t.Fatalf("it connected %v %v", list, err)
	}
}

func TestDisconnectingLastsUntilThePersonSignsInAgain(t *testing.T) {
	w := newWorld()
	w.signIn("one")
	a, err := w.Authenticate(ctx, "one")
	if err != nil {
		t.Fatal(err)
	}
	w.now = w.now.Add(time.Minute)
	_, err = w.Disconnect(ctx, w.tenant, identity.NewUserID(), a.App)
	refused(t, err, errx.TypeNotFound)
	for range 2 {
		if _, err := w.Disconnect(ctx, w.tenant, w.ann, a.App); err != nil {
			t.Fatal(err)
		}
	}
	_, err = w.Authenticate(ctx, "one")
	refused(t, err, errx.TypeAuthorization)

	w.now = w.now.Add(time.Minute)
	w.signIn("again")
	back, err := w.Authenticate(ctx, "again")
	if err != nil || back.App != a.App {
		t.Fatalf("back: %+v %v", back, err)
	}
	_, err = w.Authenticate(ctx, "one") // the other device, which nobody signed in to again
	refused(t, err, errx.TypeAuthorization)
	want := []string{connectedapp.EventConnected, connectedapp.EventDisconnected, connectedapp.EventConnected}
	if got := w.events.Types(); len(got) != len(want) || got[1] != want[1] || got[2] != want[2] {
		t.Fatalf("events: %v", got)
	}
}

func TestWhoeverLeavesLosesTheirApps(t *testing.T) {
	w := newWorld()
	w.signIn("one")
	if _, err := w.Authenticate(ctx, "one"); err != nil {
		t.Fatal(err)
	}
	if err := w.DisconnectAll(ctx, w.tenant, w.ann); err != nil {
		t.Fatal(err)
	}
	_, err := w.Authenticate(ctx, "one")
	refused(t, err, errx.TypeAuthorization)
}

func TestATokenOfWhoeverLeftConnectsNothing(t *testing.T) {
	w := newWorld()
	w.signIn("one")
	w.staff.left[w.ann] = true
	_, err := w.Authenticate(ctx, "one")
	refused(t, err, errx.TypeAuthorization)
	if len(w.events.Types()) != 0 {
		t.Fatalf("events: %v", w.events.Types())
	}
}

func TestTheLastUseIsWrittenOnceAMinute(t *testing.T) {
	w := newWorld()
	w.signIn("one")
	start := w.now
	for _, after := range []time.Duration{0, 30 * time.Second, 90 * time.Second} {
		w.now = start.Add(after)
		if _, err := w.Authenticate(ctx, "one"); err != nil {
			t.Fatal(err)
		}
		list, err := w.List(ctx, w.tenant, w.ann)
		want := start
		if after > time.Minute {
			want = w.now
		}
		if err != nil || len(list) != 1 || !list[0].LastUsedAt.Equal(want) {
			t.Fatalf("after %s: %+v %v", after, list, err)
		}
	}
}

func TestDisconnectingEndsWhatTheAppWasGiven(t *testing.T) {
	w := newWorld()
	w.signIn("one")
	a, err := w.Authenticate(ctx, "one")
	if err != nil {
		t.Fatal(err)
	}
	given := w.now
	held := func(user identity.UserID, since time.Time) bool {
		return w.Held(ctx, a.Tenant, user, a.App, since) == nil
	}
	if !held(w.ann, given) || held(identity.NewUserID(), given) {
		t.Fatal("it is held by its person alone")
	}
	if _, err := w.Disconnect(ctx, a.Tenant, w.ann, a.App); err != nil {
		t.Fatal(err)
	}
	if held(w.ann, given) {
		t.Fatal("held while disconnected")
	}
	w.now = w.now.Add(time.Minute)
	w.signIn("two")
	if _, err := w.Authenticate(ctx, "two"); err != nil {
		t.Fatal(err)
	}
	if held(w.ann, given) || !held(w.ann, w.now) {
		t.Fatal("connecting again brings back what was given before")
	}
}
