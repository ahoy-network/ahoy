package workspacekeysvc_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/platform/adapters/platformoss"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/ahoy-network/ahoy/server/internal/workspace/adapters/workspacemem"
	"github.com/ahoy-network/ahoy/server/internal/workspace/workspacesvc"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey/adapters/workspacekeymem"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey/workspacekeysvc"
)

var (
	ctx   = context.Background()
	alice = identity.NewUserID()
	bob   = identity.NewUserID()
)

type fixture struct {
	svc    *workspacekeysvc.Service
	repo   *workspacekeymem.Repository
	events *eventtest.Recorder
	tenant identity.TenantID
	ws     workspace.Workspace // alice's
	now    time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{tenant: identity.NewTenantID(), events: &eventtest.Recorder{}, repo: workspacekeymem.New(), now: time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)}
	workspaces := workspacesvc.New(workspacemem.New(), platformoss.UnlimitedPlans{}, txn.Inline{}, &eventtest.Recorder{})
	ws, err := workspaces.Create(ctx, f.tenant, alice, workspace.Create{Handle: "laptop", Name: "Laptop"})
	if err != nil {
		t.Fatal(err)
	}
	f.ws = ws
	f.svc = workspacekeysvc.New(workspacekeysvc.Deps{Repository: f.repo, Workspaces: workspaces, Tx: txn.Inline{}, Events: f.events}).
		WithClock(func() time.Time { return f.now })
	return f
}

func code(err error) errx.Type {
	var e *errx.Error
	if errx.As(err, &e) {
		return e.Type
	}
	return ""
}

func TestCreateShowsTheSecretOnceAndStoresOnlyItsHash(t *testing.T) {
	f := newFixture(t)
	issued, err := f.svc.Create(ctx, f.tenant, alice, f.ws.ID, workspacekey.Create{Name: " laptop "})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(issued.Secret, "ahk_") || issued.Key.Name != "laptop" || issued.Key.Owner != alice || issued.Key.Workspace != f.ws.ID {
		t.Fatalf("unexpected key %+v", issued)
	}
	listed, err := f.svc.List(ctx, f.tenant, alice, f.ws.ID, query.Pagination{})
	if err != nil || len(listed.Items) != 1 {
		t.Fatalf("list: %+v %v", listed, err)
	}
	stored := listed.Items[0]
	if string(stored.Hash) == issued.Secret || strings.Contains(string(stored.Hash), issued.Secret) || stored.Hint != workspacekey.HintOf(issued.Secret) {
		t.Fatalf("only the hash and a hint are stored: %+v", stored)
	}
	if got := f.events.Types(); len(got) != 1 || got[0] != workspacekey.EventCreated {
		t.Fatalf("want one created event, got %v", got)
	}
	for _, e := range f.events.Events() {
		if strings.Contains(string(e.Payload), issued.Secret) || strings.Contains(e.Summary, "laptop") {
			t.Fatalf("event must not carry the secret or the name: %s %s", e.Payload, e.Summary)
		}
	}
}

func TestOnlyTheOwnerManagesKeys(t *testing.T) {
	f := newFixture(t)
	issued, err := f.svc.Create(ctx, f.tenant, alice, f.ws.ID, workspacekey.Create{Name: "laptop"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Create(ctx, f.tenant, bob, f.ws.ID, workspacekey.Create{Name: "mine now"}); code(err) != errx.TypeNotFound {
		t.Fatalf("create by another person: want NotFound, got %v", err)
	}
	if _, err := f.svc.List(ctx, f.tenant, bob, f.ws.ID, query.Pagination{}); code(err) != errx.TypeNotFound {
		t.Fatalf("list by another person: want NotFound, got %v", err)
	}
	if _, err := f.svc.Revoke(ctx, f.tenant, bob, f.ws.ID, issued.Key.ID); code(err) != errx.TypeNotFound {
		t.Fatalf("revoke by another person: want NotFound, got %v", err)
	}
	if _, err := f.svc.Create(ctx, identity.NewTenantID(), alice, f.ws.ID, workspacekey.Create{Name: "x"}); code(err) != errx.TypeNotFound {
		t.Fatalf("create in another tenant: want NotFound, got %v", err)
	}
	if _, err := f.svc.Authenticate(ctx, issued.Secret); err != nil {
		t.Fatalf("the key must still work: %v", err)
	}
}

func TestInvalidNameStoresNothing(t *testing.T) {
	f := newFixture(t)
	if _, err := f.svc.Create(ctx, f.tenant, alice, f.ws.ID, workspacekey.Create{Name: " "}); code(err) != errx.TypeValidation {
		t.Fatalf("want Validation, got %v", err)
	}
	if got := f.events.Types(); len(got) != 0 {
		t.Fatalf("nothing should be published, got %v", got)
	}
}

func TestAuthenticateSpeaksForTheWorkspaceOfTheKey(t *testing.T) {
	f := newFixture(t)
	issued, _ := f.svc.Create(ctx, f.tenant, alice, f.ws.ID, workspacekey.Create{Name: "laptop"})
	access, err := f.svc.Authenticate(ctx, issued.Secret)
	if err != nil {
		t.Fatal(err)
	}
	if access.Tenant != f.tenant || access.Workspace != f.ws.ID || access.Owner != alice || access.Key != issued.Key.ID || access.Name != "laptop" {
		t.Fatalf("unexpected access %+v", access)
	}
}

func TestAuthenticateAnswersTheSameForEveryFailure(t *testing.T) {
	f := newFixture(t)
	issued, _ := f.svc.Create(ctx, f.tenant, alice, f.ws.ID, workspacekey.Create{Name: "laptop"})
	if _, err := f.svc.Revoke(ctx, f.tenant, alice, f.ws.ID, issued.Key.ID); err != nil {
		t.Fatal(err)
	}
	unknown, _ := workspacekey.NewSecret(f.tenant)
	foreign := "ahk_" + identity.NewTenantID().String() + "_" + issued.Secret[strings.LastIndex(issued.Secret, "_")+1:]
	messages := map[string]bool{}
	for name, secret := range map[string]string{"revoked": issued.Secret, "unknown": unknown, "other tenant": foreign, "malformed": "nope", "empty": ""} {
		_, err := f.svc.Authenticate(ctx, secret)
		if code(err) != errx.TypeAuthorization {
			t.Fatalf("%s: want Unauthorized, got %v", name, err)
		}
		messages[err.Error()] = true
	}
	if len(messages) != 1 {
		t.Fatalf("the answer must not tell the cases apart: %v", messages)
	}
}

func TestRevokeStopsTheKeyAndKeepsTheRow(t *testing.T) {
	f := newFixture(t)
	issued, _ := f.svc.Create(ctx, f.tenant, alice, f.ws.ID, workspacekey.Create{Name: "laptop"})
	f.now = f.now.Add(time.Hour)
	k, err := f.svc.Revoke(ctx, f.tenant, alice, f.ws.ID, issued.Key.ID)
	if err != nil || !k.Revoked() {
		t.Fatalf("revoke: %+v %v", k, err)
	}
	if _, err := f.svc.Authenticate(ctx, issued.Secret); code(err) != errx.TypeAuthorization {
		t.Fatalf("revoked key: want Unauthorized, got %v", err)
	}
	if listed, err := f.svc.List(ctx, f.tenant, alice, f.ws.ID, query.Pagination{}); err != nil || len(listed.Items) != 0 {
		t.Fatalf("the revoked key is still listed: %+v %v", listed, err)
	}
	if kept, err := f.repo.FindByHash(ctx, f.tenant, workspacekey.HashOf(issued.Secret)); err != nil || !kept.Revoked() {
		t.Fatalf("the row is gone: %+v %v", kept, err)
	}
	if _, err := f.svc.Revoke(ctx, f.tenant, alice, f.ws.ID, issued.Key.ID); err != nil {
		t.Fatalf("revoking again: %v", err)
	}
	if got := f.events.Types(); len(got) != 2 || got[1] != workspacekey.EventRevoked {
		t.Fatalf("want created then one revoked, got %v", got)
	}
}

func TestRevokeUnknownKey(t *testing.T) {
	f := newFixture(t)
	if _, err := f.svc.Revoke(ctx, f.tenant, alice, f.ws.ID, identity.NewWorkspaceKeyID()); code(err) != errx.TypeNotFound {
		t.Fatalf("want NotFound, got %v", err)
	}
}

func TestUseIsWrittenDownAtMostOnceAMinute(t *testing.T) {
	f := newFixture(t)
	issued, _ := f.svc.Create(ctx, f.tenant, alice, f.ws.ID, workspacekey.Create{Name: "laptop"})
	lastUsed := func() *time.Time {
		listed, _ := f.svc.List(ctx, f.tenant, alice, f.ws.ID, query.Pagination{})
		return listed.Items[0].LastUsedAt
	}
	if lastUsed() != nil {
		t.Fatal("a key never used has no last use")
	}
	first := f.now
	if _, err := f.svc.Authenticate(ctx, issued.Secret); err != nil {
		t.Fatal(err)
	}
	f.now = first.Add(30 * time.Second)
	if _, err := f.svc.Authenticate(ctx, issued.Secret); err != nil {
		t.Fatal(err)
	}
	if got := lastUsed(); got == nil || !got.Equal(first) {
		t.Fatalf("within a minute the first use stays, got %v", got)
	}
	f.now = first.Add(time.Minute)
	if _, err := f.svc.Authenticate(ctx, issued.Secret); err != nil {
		t.Fatal(err)
	}
	if got := lastUsed(); got == nil || !got.Equal(f.now) {
		t.Fatalf("after a minute the use is written, got %v", got)
	}
}

func TestRevokeWorkspaceStopsEveryKeyOnce(t *testing.T) {
	f := newFixture(t)
	first, _ := f.svc.Create(ctx, f.tenant, alice, f.ws.ID, workspacekey.Create{Name: "laptop"})
	second, _ := f.svc.Create(ctx, f.tenant, alice, f.ws.ID, workspacekey.Create{Name: "desk"})
	if _, err := f.svc.Revoke(ctx, f.tenant, alice, f.ws.ID, first.Key.ID); err != nil {
		t.Fatal(err)
	}
	for range 2 { // the event may be delivered again
		if err := f.svc.RevokeWorkspace(ctx, f.tenant, alice, f.ws.ID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.svc.Authenticate(ctx, second.Secret); code(err) != errx.TypeAuthorization {
		t.Fatalf("want Unauthorized, got %v", err)
	}
	if got := f.events.Types(); len(got) != 4 || got[3] != workspacekey.EventRevoked {
		t.Fatalf("want two created and two revoked, got %v", got)
	}
}

func TestRevokeWorkspaceStopsMoreKeysThanAPage(t *testing.T) {
	f := newFixture(t)
	secrets := []string{}
	for range 2*query.MaxLimit + 1 {
		k, err := f.svc.Create(ctx, f.tenant, alice, f.ws.ID, workspacekey.Create{Name: "laptop"})
		if err != nil {
			t.Fatal(err)
		}
		secrets = append(secrets, k.Secret)
	}
	if err := f.svc.RevokeWorkspace(ctx, f.tenant, alice, f.ws.ID); err != nil {
		t.Fatal(err)
	}
	for i, secret := range secrets {
		if _, err := f.svc.Authenticate(ctx, secret); code(err) != errx.TypeAuthorization {
			t.Fatalf("key %d still works: %v", i, err)
		}
	}
}
