package machinesvc_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/machine"
	"github.com/ahoy-network/ahoy/server/internal/machine/adapters/machinemem"
	"github.com/ahoy-network/ahoy/server/internal/machine/machinesvc"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/txn"
)

var (
	ctx   = context.Background()
	alice = identity.NewUserID()
	bob   = identity.NewUserID()
)

type fixture struct {
	t      *testing.T
	svc    *machinesvc.Service
	events *eventtest.Recorder
	tenant identity.TenantID
	now    time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{t: t, tenant: identity.NewTenantID(), events: &eventtest.Recorder{}, now: time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)}
	f.svc = machinesvc.New(machinesvc.Deps{Repository: machinemem.New(), Tx: txn.Inline{}, Events: f.events}).
		WithClock(func() time.Time { return f.now })
	return f
}

func (f *fixture) signIn(user identity.UserID, name string) machine.Issued {
	f.t.Helper()
	issued, err := f.svc.SignIn(ctx, f.tenant, user, machine.SignIn{Name: name})
	if err != nil {
		f.t.Fatal(err)
	}
	return issued
}

func (f *fixture) list(user identity.UserID) []machine.Machine {
	f.t.Helper()
	page, err := f.svc.List(ctx, user, true, query.Pagination{})
	if err != nil {
		f.t.Fatal(err)
	}
	return page.Items
}

func code(err error) errx.Type {
	var e *errx.Error
	if errx.As(err, &e) {
		return e.Type
	}
	return ""
}

func TestSignInShowsTheSecretOnceAndStoresOnlyItsHash(t *testing.T) {
	f := newFixture(t)
	issued := f.signIn(alice, " macbook ")
	if !strings.HasPrefix(issued.Secret, "ahm_") || issued.Machine.Name != "macbook" || issued.Machine.User != alice {
		t.Fatalf("unexpected machine %+v", issued)
	}
	listed := f.list(alice)
	if len(listed) != 1 || string(listed[0].Hash) != string(machine.HashOf(issued.Secret)) || listed[0].Hint != machine.HintOf(issued.Secret) {
		t.Fatalf("only the hash and a hint are stored: %+v", listed)
	}
	if got := f.events.Types(); len(got) != 1 || got[0] != machine.EventSignedIn {
		t.Fatalf("want one signed_in event, got %v", got)
	}
	for _, e := range f.events.Events() {
		if strings.Contains(string(e.Payload), issued.Secret) || strings.Contains(e.Summary, "macbook") {
			t.Fatalf("the event carries the secret or the name: %s %s", e.Payload, e.Summary)
		}
	}
}

func TestInvalidNameStoresNothing(t *testing.T) {
	f := newFixture(t)
	if _, err := f.svc.SignIn(ctx, f.tenant, alice, machine.SignIn{Name: " "}); code(err) != errx.TypeValidation {
		t.Fatalf("want Validation, got %v", err)
	}
	if len(f.list(alice)) != 0 || len(f.events.Types()) != 0 {
		t.Fatal("something was stored or published")
	}
}

func TestAuthenticateSaysWhoseItIsAndWhenItWasUsed(t *testing.T) {
	f := newFixture(t)
	issued := f.signIn(alice, "macbook")
	use := func() time.Time {
		t.Helper()
		got, err := f.svc.Authenticate(ctx, issued.Secret)
		want := machine.Access{Machine: issued.Machine.ID, Name: "macbook", User: alice}
		if err != nil || got != want {
			t.Fatalf("authenticate: %+v %v", got, err)
		}
		return *f.list(alice)[0].LastUsedAt
	}
	first := use()
	f.now = f.now.Add(30 * time.Second)
	if !use().Equal(first) {
		t.Fatal("the use moved twice in a minute")
	}
	f.now = f.now.Add(time.Minute)
	if !use().Equal(f.now) {
		t.Fatal("the use did not move after a minute")
	}
}

func TestARevokedMachineStopsAtOnce(t *testing.T) {
	f := newFixture(t)
	issued := f.signIn(alice, "macbook")
	if _, err := f.svc.Revoke(ctx, bob, issued.Machine.ID); code(err) != errx.TypeNotFound {
		t.Fatalf("revoke by another person: want NotFound, got %v", err)
	}
	if _, err := f.svc.Authenticate(ctx, issued.Secret); err != nil {
		t.Fatalf("it must still work: %v", err)
	}
	for range 2 { // the second time changes nothing
		m, err := f.svc.Revoke(ctx, alice, issued.Machine.ID)
		if err != nil || !m.Revoked() {
			t.Fatalf("revoke: %+v %v", m, err)
		}
	}
	if got := f.events.Types(); len(got) != 2 || got[1] != machine.EventRevoked {
		t.Fatalf("want one revoked event, got %v", got)
	}
	unknown, _ := machine.NewSecret(f.tenant)
	for name, secret := range map[string]string{"revoked": issued.Secret, "unknown": unknown, "malformed": "ahm_x"} {
		if _, err := f.svc.Authenticate(ctx, secret); code(err) != errx.TypeAuthorization || err.Error() != machine.ErrInvalidSecret().Error() {
			t.Fatalf("%s: got %v", name, err)
		}
	}
}

func TestAMachineIsOfItsPersonInEveryTeam(t *testing.T) {
	f := newFixture(t)
	here := f.signIn(alice, "desk")
	f.tenant = identity.NewTenantID()
	there := f.signIn(alice, "laptop")
	if got := f.list(alice); len(got) != 2 {
		t.Fatalf("listed %+v", got)
	}
	if _, err := f.svc.Revoke(ctx, alice, here.Machine.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Authenticate(ctx, here.Secret); code(err) == "" {
		t.Fatalf("revoked: %v", err)
	}
	if _, err := f.svc.Authenticate(ctx, there.Secret); err != nil {
		t.Fatalf("the other: %v", err)
	}
}

func TestALimitedMachineSaysToWhichTeam(t *testing.T) {
	f := newFixture(t)
	issued, there := f.signIn(alice, "desk"), identity.NewTenantID()
	limited := func(only identity.TenantID) {
		t.Helper()
		for range 2 { // the second time changes nothing
			if _, err := f.svc.Limit(ctx, alice, issued.Machine.ID, only); err != nil {
				t.Fatal(err)
			}
		}
		if got, err := f.svc.Authenticate(ctx, issued.Secret); err != nil || got.Only != only {
			t.Fatalf("access %+v %v, want only %v", got, err, only)
		}
	}
	limited(there)
	limited(identity.TenantID{})
	if got := f.events.Types(); len(got) != 3 || got[1] != machine.EventLimitChanged || got[2] != machine.EventLimitChanged {
		t.Fatalf("events %v", got)
	}
	if _, err := f.svc.Limit(ctx, bob, issued.Machine.ID, there); code(err) != errx.TypeNotFound {
		t.Fatalf("by another person: %v", err)
	}
	if _, err := f.svc.Revoke(ctx, alice, issued.Machine.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Limit(ctx, alice, issued.Machine.ID, there); code(err) != errx.TypeConflict {
		t.Fatalf("a revoked one: %v", err)
	}
}
