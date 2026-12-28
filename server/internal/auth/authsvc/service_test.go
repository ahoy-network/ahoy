package authsvc_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/auth"
	"github.com/ahoy-network/ahoy/server/internal/auth/adapters/authfake"
	"github.com/ahoy-network/ahoy/server/internal/auth/authsvc"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/platform"
	"github.com/ahoy-network/ahoy/server/internal/platform/adapters/platformoss"
	"github.com/ahoy-network/ahoy/server/internal/txn"
)

var (
	ctx    = context.Background()
	tenant = platform.Tenant{ID: identity.NewTenantID(), Name: "Acme"}
	user   = identity.NewUserID()
	org    = identity.NewOrganizationID()
)

type env struct {
	svc  *authsvc.Service
	idp  *authfake.Provider
	repo *authfake.Repository
	rec  *eventtest.Recorder
	now  time.Time
}

func (e *env) clock() time.Time { return e.now }

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{idp: authfake.NewProvider(), repo: authfake.NewRepository(), rec: &eventtest.Recorder{}, now: time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)}
	verifier := authfake.Verifier{P: e.idp, Now: e.clock}
	e.svc = authsvc.New(e.idp, verifier, e.repo, platformoss.SingleTenant{Tenant: tenant}, txn.Inline{}, e.rec,
		authsvc.Options{SessionTTL: 24 * time.Hour, PostLogoutURL: "https://app.test/login"},
		slog.New(slog.NewTextHandler(io.Discard, nil))).WithClock(e.clock)
	return e
}

func (e *env) identity(ttl time.Duration) authfake.Identity {
	return authfake.Identity{User: user, Org: org, Email: "a@b.c", Name: "Ann", TTL: ttl,
		Permissions: []permission.Permission{permission.WorkspaceRead}}
}

func errType(err error) errx.Type {
	var ex *errx.Error
	if errors.As(err, &ex) {
		return ex.Type
	}
	return ""
}

func TestBeginLoginIsRandomAndUsesS256(t *testing.T) {
	e := newEnv(t)
	a, err := e.svc.BeginLogin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := e.svc.BeginLogin(ctx)
	if a.State == b.State || a.Verifier == b.Verifier || a.Nonce == b.Nonce {
		t.Fatal("state, verifier and nonce must differ between logins")
	}
	if a.State == "" || len(a.Verifier) < 43 || a.URL == "" {
		t.Fatalf("incomplete login: %+v", a)
	}
}

func TestCompleteLoginOpensSession(t *testing.T) {
	e := newEnv(t)
	e.idp.Codes["good"] = e.identity(time.Hour)
	g, err := e.svc.CompleteLogin(ctx, "good", "verifier")
	if err != nil {
		t.Fatal(err)
	}
	p := g.Principal
	if p.User != user || p.Organization != org || p.Tenant != tenant.ID || p.Email != "a@b.c" || p.Name != "Ann" || !p.Has(permission.WorkspaceRead) {
		t.Fatalf("principal wrong: %+v", p)
	}
	if g.Token == "" || e.repo.Len() != 1 {
		t.Fatal("session cookie token and a stored session expected")
	}
	if !g.ExpiresAt.Equal(e.now.Add(24 * time.Hour)) {
		t.Fatalf("session expiry: %v", g.ExpiresAt)
	}
	// the cookie token is never stored, only its hash
	if _, err := e.repo.FindByTokenHash(ctx, []byte(g.Token)); err == nil {
		t.Fatal("raw token must not be a lookup key")
	}
	if got, err := e.svc.Session(ctx, g.Token); err != nil || got.User != user {
		t.Fatalf("session lookup: %v", err)
	}
}

func TestCompleteLoginRejects(t *testing.T) {
	e := newEnv(t)
	if _, err := e.svc.CompleteLogin(ctx, "", "v"); errType(err) != errx.TypeValidation {
		t.Fatalf("empty code: %v", err)
	}
	if _, err := e.svc.CompleteLogin(ctx, "unknown", "v"); errType(err) != errx.TypeAuthorization {
		t.Fatalf("unknown code: %v", err)
	}
	if e.repo.Len() != 0 {
		t.Fatal("no session on failure")
	}
}

func TestSessionErrors(t *testing.T) {
	e := newEnv(t)
	for name, token := range map[string]string{"empty": "", "unknown": "nope"} {
		if _, err := e.svc.Session(ctx, token); errType(err) != errx.TypeAuthorization {
			t.Errorf("%s: want unauthorized, got %v", name, err)
		}
	}
}

func TestSessionExpires(t *testing.T) {
	e := newEnv(t)
	e.idp.Codes["c"] = e.identity(time.Hour)
	g, _ := e.svc.CompleteLogin(ctx, "c", "v")
	e.now = e.now.Add(25 * time.Hour)
	if _, err := e.svc.Session(ctx, g.Token); errType(err) != errx.TypeAuthorization {
		t.Fatalf("want unauthorized after TTL, got %v", err)
	}
	if e.repo.Len() != 0 {
		t.Fatal("expired session should be deleted")
	}
}

func TestSessionRefreshesNearAccessExpiry(t *testing.T) {
	e := newEnv(t)
	e.idp.Codes["c"] = e.identity(time.Hour)
	g, _ := e.svc.CompleteLogin(ctx, "c", "v")
	before := len(e.idp.Tokens)
	e.now = e.now.Add(59*time.Minute + 45*time.Second) // within the 30s leeway
	if _, err := e.svc.Session(ctx, g.Token); err != nil {
		t.Fatal(err)
	}
	if len(e.idp.Tokens) != before+1 {
		t.Fatal("a new access token should have been minted by the refresh")
	}
	// next call: access token is fresh, no further refresh
	n := len(e.idp.Tokens)
	if _, err := e.svc.Session(ctx, g.Token); err != nil {
		t.Fatal(err)
	}
	if len(e.idp.Tokens) != n {
		t.Fatal("must not refresh twice")
	}
}

func TestRefreshFailureEndsSession(t *testing.T) {
	e := newEnv(t)
	e.idp.Codes["c"] = e.identity(time.Hour)
	g, _ := e.svc.CompleteLogin(ctx, "c", "v")
	e.idp.Refreshes = map[string]authfake.Identity{} // provider forgot the refresh token
	e.now = e.now.Add(2 * time.Hour)
	if _, err := e.svc.Session(ctx, g.Token); errType(err) != errx.TypeAuthorization {
		t.Fatalf("want unauthorized, got %v", err)
	}
	if e.repo.Len() != 0 {
		t.Fatal("session must be removed when refresh is refused")
	}
}

func TestProviderOutageKeepsSession(t *testing.T) {
	e := newEnv(t)
	e.idp.Codes["c"] = e.identity(time.Hour)
	g, _ := e.svc.CompleteLogin(ctx, "c", "v")
	e.idp.FailNext = errx.External("idp down")
	e.now = e.now.Add(2 * time.Hour)
	if _, err := e.svc.Session(ctx, g.Token); errType(err) != errx.TypeExternal {
		t.Fatalf("want external error, got %v", err)
	}
	if e.repo.Len() != 1 {
		t.Fatal("a provider outage must not log people out")
	}
	if _, err := e.svc.Session(ctx, g.Token); err != nil {
		t.Fatalf("session should recover when the provider is back: %v", err)
	}
}

func TestDatabaseOutageWhileRefreshingIsNotASignOut(t *testing.T) {
	e := newEnv(t)
	e.idp.Codes["c"] = e.identity(time.Hour)
	g, _ := e.svc.CompleteLogin(ctx, "c", "v")
	e.now = e.now.Add(2 * time.Hour)
	finds := 0
	e.repo.FailFind = func() error {
		if finds++; finds == 2 { // the one under the refresh lock
			return errx.Internal("database down")
		}
		return nil
	}
	if _, err := e.svc.Session(ctx, g.Token); errType(err) != errx.TypeInternal {
		t.Fatalf("want internal error, got %v", err)
	}
	if _, err := e.svc.Session(ctx, g.Token); err != nil {
		t.Fatalf("session should recover with the database: %v", err)
	}
}

// flakyVerifier fails with err while it is set.
type flakyVerifier struct {
	auth.Verifier
	err error
}

func (v *flakyVerifier) Verify(ctx context.Context, token string) (auth.Claims, error) {
	if v.err != nil {
		return auth.Claims{}, v.err
	}
	return v.Verifier.Verify(ctx, token)
}

func TestVerifierOutageWhileRefreshingKeepsTheNewTokens(t *testing.T) {
	e := newEnv(t)
	verifier := &flakyVerifier{Verifier: authfake.Verifier{P: e.idp, Now: e.clock}}
	svc := authsvc.New(e.idp, verifier, e.repo, platformoss.SingleTenant{Tenant: tenant}, txn.Inline{}, e.rec,
		authsvc.Options{SessionTTL: 24 * time.Hour}, slog.New(slog.NewTextHandler(io.Discard, nil))).WithClock(e.clock)
	e.idp.Codes["c"] = e.identity(time.Hour)
	g, _ := svc.CompleteLogin(ctx, "c", "v")
	e.now = e.now.Add(2 * time.Hour)
	verifier.err = errx.External("keys unavailable")
	if _, err := svc.Session(ctx, g.Token); errType(err) != errx.TypeExternal {
		t.Fatalf("want external error, got %v", err)
	}
	verifier.err = nil
	minted := len(e.idp.Tokens)
	if _, err := svc.Session(ctx, g.Token); err != nil {
		t.Fatalf("session should recover with the verifier: %v", err)
	}
	if len(e.idp.Tokens) != minted {
		t.Fatal("the tokens of the first refresh were lost")
	}
}

func TestBearer(t *testing.T) {
	e := newEnv(t)
	e.idp.Tokens["tok"] = e.identity(time.Hour)
	p, err := e.svc.Bearer(ctx, "tok")
	if err != nil {
		t.Fatal(err)
	}
	if p.User != user || p.Tenant != tenant.ID || !p.Session.IsZero() || !p.Has(permission.WorkspaceRead) {
		t.Fatalf("principal: %+v", p)
	}
	for _, bad := range []string{"", "garbage"} {
		if _, err := e.svc.Bearer(ctx, bad); errType(err) != errx.TypeAuthorization {
			t.Errorf("%q: want unauthorized, got %v", bad, err)
		}
	}
}

func TestLogout(t *testing.T) {
	e := newEnv(t)
	e.idp.Codes["c"] = e.identity(time.Hour)
	g, _ := e.svc.CompleteLogin(ctx, "c", "v")
	redirect, err := e.svc.Logout(ctx, g.Token)
	if err != nil {
		t.Fatal(err)
	}
	if redirect == "" || redirect == "https://app.test/login" {
		t.Fatalf("should redirect through the provider end-session URL, got %q", redirect)
	}
	if e.repo.Len() != 0 || len(e.idp.Revoked) != 1 {
		t.Fatalf("session deleted and refresh revoked expected (sessions=%d revoked=%v)", e.repo.Len(), e.idp.Revoked)
	}
	if _, err := e.svc.Session(ctx, g.Token); err == nil {
		t.Fatal("session must be dead after logout")
	}
	for _, token := range []string{"", "unknown"} {
		if r, err := e.svc.Logout(ctx, token); err != nil || r != "https://app.test/login" {
			t.Fatalf("logout without a session should be a no-op redirect, got %q %v", r, err)
		}
	}
}

func TestSessionEventsArePublished(t *testing.T) {
	e := newEnv(t)
	e.idp.Codes["c"] = e.identity(time.Hour)
	if _, err := e.svc.CompleteLogin(ctx, "unknown", "v"); err == nil || len(e.rec.Events()) != 0 {
		t.Fatalf("a failed sign-in publishes nothing: %v %v", err, e.rec.Types())
	}
	g, err := e.svc.CompleteLogin(ctx, "c", "v")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Logout(ctx, g.Token); err != nil {
		t.Fatal(err)
	}
	if got := e.rec.Types(); !slices.Equal(got, []string{auth.EventSignedIn, auth.EventSignedOut}) {
		t.Fatalf("events: %v", got)
	}
	for _, ev := range e.rec.Events() {
		if ev.Tenant != tenant.ID || ev.Actor.User != user || ev.Subject.ID != user.String() || !ev.OccurredAt.Equal(e.now) {
			t.Fatalf("event envelope: %+v", ev)
		}
	}
	// Logging out without a session is not a sign-out.
	if _, err := e.svc.Logout(ctx, g.Token); err != nil || len(e.rec.Events()) != 2 {
		t.Fatalf("second logout: %v %v", err, e.rec.Types())
	}
}

func TestSignInFailsWhenItsEventCannotBeStored(t *testing.T) {
	e := newEnv(t)
	e.idp.Codes["c"] = e.identity(time.Hour)
	e.rec.Err = errx.Internal("outbox down")
	if _, err := e.svc.CompleteLogin(ctx, "c", "v"); errType(err) != errx.TypeInternal {
		t.Fatalf("want the publish error, got %v", err)
	}
}

func TestHashTokenStable(t *testing.T) {
	a, b := authsvc.HashToken("x"), authsvc.HashToken("x")
	if string(a) != string(b) || len(a) != 32 || string(a) == string(authsvc.HashToken("y")) {
		t.Fatal("hash must be deterministic SHA-256")
	}
	var _ auth.Commands = (*authsvc.Service)(nil)
}
