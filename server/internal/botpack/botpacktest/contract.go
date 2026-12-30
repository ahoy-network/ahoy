// Package botpacktest has the contract every botpack.Store keeps.
package botpacktest

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/botpack"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/setting"
)

// Bots are the workspaces a repository needs to exist, and their tenants.
type Bots map[identity.WorkspaceID]identity.TenantID

// RunRepositoryContract runs the suite. open returns an empty repository.
func RunRepositoryContract(t *testing.T, open func(t *testing.T, bots Bots) botpack.Store) {
	t.Helper()
	ctx := context.Background()
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	ok := func(t *testing.T, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	missing := func(t *testing.T, what string, err error) {
		t.Helper()
		var ex *errx.Error
		if !errx.As(err, &ex) || ex.Type != errx.TypeNotFound {
			t.Errorf("%s: got %v, want NotFound", what, err)
		}
	}
	same := func(t *testing.T, what string, got, want any) {
		t.Helper()
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n got %+v\nwant %+v", what, got, want)
		}
	}
	tenant, other, ann, bob := identity.NewTenantID(), identity.NewTenantID(), identity.NewUserID(), identity.NewUserID()
	most := 9.0
	manifest := botpack.Manifest{
		Version: 1, Name: "Browser", About: "Reads",
		Settings: []botpack.Setting{{Spec: setting.Spec{ID: "tone", Name: "Tone", Type: "select", Options: []setting.Option{{Value: "a", Name: "A"}}, Max: &most, Default: "a"}, Env: "TONE"}},
		Pages:    []botpack.Page{{ID: "chrome", Name: "Chrome", Port: 6080, Path: "/", Access: "owner"}},
		Scale:    botpack.Scale{Conversations: botpack.Range{Default: 1, Max: 4}, Environments: botpack.Range{Default: 1, Max: 1}},
		Size:     botpack.Size{MemoryMB: 1024, CPU: 0.5},
	}
	pack := func(by identity.UserID) botpack.Package {
		return botpack.Package{ID: identity.NewBotPackageID(), Tenant: tenant, By: by, Size: 5, CreatedAt: at}
	}

	t.Run("a package", func(t *testing.T) {
		bot := identity.NewWorkspaceID()
		repo := open(t, Bots{bot: tenant})
		p, unused, its := pack(ann), pack(ann), pack(bob)
		for _, x := range []botpack.Package{p, unused, its} {
			ok(t, repo.Create(ctx, x))
		}
		got, err := repo.Lock(ctx, tenant, p.ID)
		ok(t, err)
		same(t, "as it was made", got, p)
		_, err = repo.Lock(ctx, other, p.ID)
		missing(t, "of another tenant", err)

		ok(t, repo.AddPart(ctx, tenant, p.ID, botpack.Part{Offset: 3, Data: []byte("lo")}))
		ok(t, repo.AddPart(ctx, tenant, p.ID, botpack.Part{Data: []byte("hel")}))
		content, err := repo.Content(ctx, tenant, p.ID)
		ok(t, err)
		same(t, "content", string(content), "hello")
		if content, err = repo.Content(ctx, other, p.ID); err != nil || len(content) != 0 {
			t.Errorf("another tenant reads %q, %v", content, err)
		}

		p.Received, p.Manifest, p.Workspace = 5, &manifest, bot
		ok(t, repo.Update(ctx, p))
		got, err = repo.Lock(ctx, tenant, p.ID)
		ok(t, err)
		same(t, "once complete", got, p)

		ok(t, repo.DropUnused(ctx, other, ann))
		_, err = repo.Lock(ctx, tenant, unused.ID)
		ok(t, err)
		ok(t, repo.DropUnused(ctx, tenant, ann))
		_, err = repo.Lock(ctx, tenant, unused.ID)
		missing(t, "one never installed", err)
		for _, x := range []botpack.Package{p, its} {
			_, err = repo.Lock(ctx, tenant, x.ID)
			ok(t, err)
		}
		ok(t, repo.Delete(ctx, other, its.ID))
		_, err = repo.Lock(ctx, tenant, its.ID)
		ok(t, err)
		ok(t, repo.Delete(ctx, tenant, its.ID))
		_, err = repo.Lock(ctx, tenant, its.ID)
		missing(t, "a deleted one", err)
	})

	t.Run("a setup", func(t *testing.T) {
		bot, empty := identity.NewWorkspaceID(), identity.NewWorkspaceID()
		repo := open(t, Bots{bot: tenant, empty: tenant})
		install := func() botpack.Package {
			t.Helper()
			p := pack(ann)
			p.Received, p.Manifest, p.Workspace = 5, &manifest, bot
			ok(t, repo.Create(ctx, p))
			ok(t, repo.Update(ctx, p))
			return p
		}
		first := install()
		s := botpack.Setup{
			Tenant: tenant, Workspace: bot, Package: first.ID, Manifest: manifest, Values: map[string]string{"tone": "a"},
			Secrets:       map[string]botpack.Secret{"key": {Value: "s3cret", By: ann}, "its": {Value: "another", By: bob}},
			Conversations: 3, Published: map[string]bool{"links": true}, Revision: 1, UpdatedAt: at,
		}
		_, err := repo.LockSetup(ctx, tenant, bot)
		missing(t, "before there is one", err)
		ok(t, repo.SaveSetup(ctx, s))
		got, err := repo.LockSetup(ctx, tenant, bot)
		ok(t, err)
		same(t, "as it was saved", got, s)
		_, err = repo.Setup(ctx, other, bot)
		missing(t, "of another tenant", err)
		in, err := repo.FindTenant(ctx, bot)
		ok(t, err)
		same(t, "its tenant", in, tenant)
		_, err = repo.FindTenant(ctx, empty)
		missing(t, "the tenant of one without a package", err)

		second := install()
		s.Package, s.Revision, s.Environments = second.ID, 2, 1
		s.Published = map[string]bool{}
		s.Values, s.Secrets = map[string]string{}, map[string]botpack.Secret{"key": {Value: "new", By: bob}}
		ok(t, repo.SaveSetup(ctx, s))
		ok(t, repo.Delete(ctx, tenant, first.ID))
		got, err = repo.Setup(ctx, tenant, bot)
		ok(t, err)
		same(t, "with another package", got, s)

		ok(t, repo.ForgetSetup(ctx, other, bot))
		_, err = repo.Setup(ctx, tenant, bot)
		ok(t, err)
		ok(t, repo.ForgetSetup(ctx, tenant, bot))
		_, err = repo.Setup(ctx, tenant, bot)
		missing(t, "a forgotten one", err)
		_, err = repo.Lock(ctx, tenant, second.ID)
		missing(t, "its package", err)
		_, err = repo.Setup(ctx, tenant, empty)
		missing(t, "a bot without a package", err)
	})
}
