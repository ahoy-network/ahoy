package personsvc_test

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/person"
	"github.com/ahoy-network/ahoy/server/internal/person/adapters/personmem"
	"github.com/ahoy-network/ahoy/server/internal/person/personsvc"
	"github.com/ahoy-network/ahoy/server/internal/txn"
)

var (
	ctx    = context.Background()
	tenant = identity.NewTenantID()
	at     = time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)
)

func newService() (*personsvc.Service, *eventtest.Recorder) {
	rec := &eventtest.Recorder{}
	return personsvc.New(personmem.New(), txn.Inline{}, rec).WithClock(func() time.Time { return at }), rec
}

func signIn(email string) person.SignIn {
	return person.SignIn{Tenant: tenant, User: identity.NewUserID(), Organization: identity.NewOrganizationID(), Name: "Ann", Email: email, At: at}
}

func errType(err error) errx.Type {
	var ex *errx.Error
	if errors.As(err, &ex) {
		return ex.Type
	}
	return ""
}

func TestRecordSignInIsIdempotentAndRefreshesTheProfile(t *testing.T) {
	svc, rec := newService()
	in := signIn("ann@acme.test")
	for range 2 {
		if err := svc.RecordSignIn(ctx, in); err != nil {
			t.Fatal(err)
		}
	}
	if got := rec.Types(); !slices.Equal(got, []string{person.EventJoined}) {
		t.Fatalf("joined once: %v", got)
	}
	in.At, in.Name, in.Email = at.Add(time.Hour), "", "new@acme.test"
	if err := svc.RecordSignIn(ctx, in); err != nil {
		t.Fatal(err)
	}
	p, err := svc.Get(ctx, tenant, in.User)
	if err != nil || p.Handle != "ann" || p.Name != "Ann" || p.Email != "new@acme.test" || !p.LastSeenAt.Equal(in.At) || !p.CreatedAt.Equal(at) {
		t.Fatalf("handle and unknown fields are kept, known ones refreshed: %+v %v", p, err)
	}
}

func TestRecordSignInFindsAFreeHandle(t *testing.T) {
	svc, _ := newService()
	for i := 1; i <= 22; i++ {
		in := signIn("ann@acme.test")
		if err := svc.RecordSignIn(ctx, in); err != nil {
			t.Fatal(err)
		}
		want := "ann-" + strconv.Itoa(i)
		switch {
		case i == 1:
			want = "ann"
		case i > 20:
			want = "ann-" + in.User.String()[:8]
		}
		if p, _ := svc.Get(ctx, tenant, in.User); p.Handle != want {
			t.Fatalf("person %d: got %q, want %q", i, p.Handle, want)
		}
	}
}

func TestRecordSignInValidates(t *testing.T) {
	svc, _ := newService()
	if err := svc.RecordSignIn(ctx, person.SignIn{}); errType(err) != errx.TypeValidation {
		t.Fatalf("want validation, got %v", err)
	}
}

func TestChangeHandle(t *testing.T) {
	svc, rec := newService()
	ann, bob := signIn("ann@acme.test"), signIn("bob@acme.test")
	_, _ = svc.RecordSignIn(ctx, ann), svc.RecordSignIn(ctx, bob)

	p, err := svc.ChangeHandle(ctx, tenant, ann.User, person.ChangeHandle{Handle: "anna"})
	if err != nil || p.Handle != "anna" {
		t.Fatalf("rename: %+v %v", p, err)
	}
	if _, err := svc.ChangeHandle(ctx, tenant, ann.User, person.ChangeHandle{Handle: "anna"}); err != nil {
		t.Fatalf("same handle is a no-op: %v", err)
	}
	if got := rec.Types(); !slices.Equal(got, []string{person.EventJoined, person.EventJoined, person.EventHandleChanged}) {
		t.Fatalf("events: %v", got)
	}
	for name, tc := range map[string]struct {
		user   identity.UserID
		handle string
		want   errx.Type
	}{
		"taken":   {ann.User, "bob", errx.TypeConflict},
		"invalid": {ann.User, "Ann!", errx.TypeValidation},
		"unknown": {identity.NewUserID(), "zoe", errx.TypeNotFound},
	} {
		if _, err := svc.ChangeHandle(ctx, tenant, tc.user, person.ChangeHandle{Handle: tc.handle}); errType(err) != tc.want {
			t.Errorf("%s: want %s, got %v", name, tc.want, err)
		}
	}
}

func TestChangeProfileKeepsAChosenName(t *testing.T) {
	svc, rec := newService()
	in := signIn("ann@acme.test")
	if err := svc.RecordSignIn(ctx, in); err != nil {
		t.Fatal(err)
	}
	for range 2 { // the same again changes nothing
		if _, err := svc.ChangeProfile(ctx, tenant, in.User, person.Profile{Name: "Ann Bell", Title: " CFO "}); err != nil {
			t.Fatal(err)
		}
	}
	if got := rec.Types(); !slices.Equal(got, []string{person.EventJoined, person.EventProfileChanged}) {
		t.Fatalf("events: %v", got)
	}
	in.At, in.Name = at.Add(time.Hour), "Ann From Iamkit"
	if err := svc.RecordSignIn(ctx, in); err != nil {
		t.Fatal(err)
	}
	if p, _ := svc.Get(ctx, tenant, in.User); p.Name != "Ann Bell" || p.Title != "CFO" || !p.LastSeenAt.Equal(in.At) {
		t.Fatalf("signing in: %+v", p)
	}
	if _, err := svc.ChangeProfile(ctx, tenant, in.User, person.Profile{}); errType(err) != errx.TypeValidation {
		t.Fatalf("want validation, got %v", err)
	}
	if _, err := svc.ChangeProfile(ctx, tenant, identity.NewUserID(), person.Profile{Name: "Zoe"}); errType(err) != errx.TypeNotFound {
		t.Fatalf("want not found, got %v", err)
	}
}

func TestHere(t *testing.T) {
	svc, rec := newService()
	now := at
	svc.WithClock(func() time.Time { return now })
	in := signIn("ann@acme.test")
	here := func(want bool) {
		t.Helper()
		if arrived, err := svc.Here(ctx, tenant, in.User); err != nil || arrived != want {
			t.Fatalf("arrived %v %v, want %v", arrived, err, want)
		}
	}
	here(false) // nobody knows them yet
	if err := svc.RecordSignIn(ctx, in); err != nil {
		t.Fatal(err)
	}
	here(true)
	now = now.Add(20 * time.Second)
	here(false)
	if p, _ := svc.Get(ctx, tenant, in.User); !p.Online(now.Add(44*time.Second)) || p.Online(now.Add(45*time.Second)) {
		t.Fatalf("a heartbeat may be missed, and no more: %+v", p)
	}
	now = now.Add(time.Hour)
	here(true)

	for range 2 { // hiding it again changes nothing
		if p, err := svc.HidePresence(ctx, tenant, in.User, true); err != nil || !p.HidesPresence || !p.HereAt.IsZero() {
			t.Fatalf("hide: %+v %v", p, err)
		}
	}
	here(false)
	if p, _ := svc.Get(ctx, tenant, in.User); !p.HereAt.IsZero() || p.Online(now) {
		t.Fatalf("nothing is kept while it is hidden: %+v", p)
	}
	if p, err := svc.HidePresence(ctx, tenant, in.User, false); err != nil || !p.Online(now) {
		t.Fatalf("show: %+v %v", p, err)
	}
	if got := rec.Types(); !slices.Equal(got, []string{person.EventJoined, person.EventProfileChanged, person.EventProfileChanged}) {
		t.Fatalf("being here is no event: %v", got)
	}
}
