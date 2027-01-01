// Package workspacetest holds the Repository contract suite run against every
// adapter (in-memory and Postgres), so they cannot drift apart.
package workspacetest

import (
	"context"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
)

func sample(tenant identity.TenantID, owner identity.UserID, handle string, at time.Time) workspace.Workspace {
	return workspace.Workspace{
		ID: identity.NewWorkspaceID(), Tenant: tenant, Owner: owner, Handle: handle, Name: "WS " + handle,
		Description: "d", Visibility: workspace.VisibilityPrivate, WakePolicy: workspace.WakePeople, Files: file.AgentsFree, Reads: workspace.ReachHere, Writes: workspace.ReachHere, Outside: workspace.OutsideThread, CreatedAt: at, UpdatedAt: at,
	}
}

func code(err error) errx.Type {
	var e *errx.Error
	if errx.As(err, &e) {
		return e.Type
	}
	return ""
}

// RunRepositoryContract exercises a workspace.Repository. newRepo must return
// an empty repository each call.
func RunRepositoryContract(t *testing.T, newRepo func(t *testing.T) workspace.Repository) {
	ctx := context.Background()
	tenantA, tenantB := identity.NewTenantID(), identity.NewTenantID()
	alice, bob := identity.NewUserID(), identity.NewUserID()
	t0 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

	t.Run("create then find", func(t *testing.T) {
		r := newRepo(t)
		w := sample(tenantA, alice, "main", t0)
		w.Bot = true
		if err := r.Create(ctx, w); err != nil {
			t.Fatal(err)
		}
		got, err := r.Find(ctx, tenantA, alice, w.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.ID != w.ID || !got.Bot || got.Handle != "main" || got.Visibility != workspace.VisibilityPrivate ||
			got.WakePolicy != workspace.WakePeople || got.Paused || got.ShowSession || !got.CreatedAt.Equal(t0) {
			t.Fatalf("round trip mismatch: %+v", got)
		}
	})

	t.Run("handle is unique per owner and tenant", func(t *testing.T) {
		r := newRepo(t)
		if err := r.Create(ctx, sample(tenantA, alice, "dup", t0)); err != nil {
			t.Fatal(err)
		}
		if err := r.Create(ctx, sample(tenantA, alice, "dup", t0)); code(err) != errx.TypeConflict {
			t.Fatalf("want Conflict, got %v", err)
		}
		for _, w := range []workspace.Workspace{sample(tenantA, bob, "dup", t0), sample(tenantB, alice, "dup", t0)} {
			if err := r.Create(ctx, w); err != nil {
				t.Fatalf("same handle for another owner/tenant must be allowed: %v", err)
			}
		}
	})

	t.Run("find is scoped by tenant and owner", func(t *testing.T) {
		r := newRepo(t)
		w := sample(tenantA, alice, "mine", t0)
		if err := r.Create(ctx, w); err != nil {
			t.Fatal(err)
		}
		if _, err := r.Find(ctx, tenantA, bob, w.ID); code(err) != errx.TypeNotFound {
			t.Fatalf("other owner: want NotFound, got %v", err)
		}
		if _, err := r.Find(ctx, tenantB, alice, w.ID); code(err) != errx.TypeNotFound {
			t.Fatalf("other tenant: want NotFound, got %v", err)
		}
		if _, err := r.Find(ctx, tenantA, alice, identity.NewWorkspaceID()); code(err) != errx.TypeNotFound {
			t.Fatalf("unknown id: want NotFound, got %v", err)
		}
	})

	t.Run("find by handle is scoped by tenant and owner", func(t *testing.T) {
		r := newRepo(t)
		mine := sample(tenantA, alice, "main", t0)
		for _, w := range []workspace.Workspace{sample(tenantA, bob, "main", t0), sample(tenantB, alice, "main", t0), mine, sample(tenantA, bob, "his", t0)} {
			if err := r.Create(ctx, w); err != nil {
				t.Fatal(err)
			}
		}
		if got, err := r.FindByHandle(ctx, tenantA, alice, "main"); err != nil || got.ID != mine.ID {
			t.Fatalf("got %+v %v", got, err)
		}
		for _, handle := range []string{"his", "mai", ""} {
			if _, err := r.FindByHandle(ctx, tenantA, alice, handle); code(err) != errx.TypeNotFound {
				t.Errorf("%q: want NotFound, got %v", handle, err)
			}
		}
	})

	t.Run("list is scoped, newest first, paginated", func(t *testing.T) {
		r := newRepo(t)
		for i, h := range []string{"a", "b", "c"} {
			if err := r.Create(ctx, sample(tenantA, alice, h, t0.Add(time.Duration(i)*time.Minute))); err != nil {
				t.Fatal(err)
			}
		}
		_ = r.Create(ctx, sample(tenantA, bob, "other-owner", t0))
		_ = r.Create(ctx, sample(tenantB, alice, "other-tenant", t0))

		page, err := r.List(ctx, tenantA, workspace.Filter{Owner: &alice}, query.Pagination{Limit: 2})
		if err != nil {
			t.Fatal(err)
		}
		if page.Page.Total != 3 || len(page.Items) != 2 || page.Items[0].Handle != "c" || page.Items[1].Handle != "b" {
			t.Fatalf("first page wrong: %+v", page)
		}
		next, err := r.List(ctx, tenantA, workspace.Filter{Owner: &alice}, query.Pagination{Limit: 2, Offset: 2})
		if err != nil {
			t.Fatal(err)
		}
		if len(next.Items) != 1 || next.Items[0].Handle != "a" {
			t.Fatalf("second page wrong: %+v", next)
		}
		all, err := r.List(ctx, tenantA, workspace.Filter{}, query.Pagination{})
		if err != nil {
			t.Fatal(err)
		}
		if all.Page.Total != 4 {
			t.Fatalf("no owner filter should list every owner of the tenant, got %d", all.Page.Total)
		}
	})

	t.Run("find many crosses owners but not tenants", func(t *testing.T) {
		r := newRepo(t)
		mine, theirs, foreign := sample(tenantA, alice, "a", t0), sample(tenantA, bob, "b", t0), sample(tenantB, alice, "c", t0)
		for _, w := range []workspace.Workspace{mine, theirs, foreign} {
			if err := r.Create(ctx, w); err != nil {
				t.Fatal(err)
			}
		}
		got, err := r.FindMany(ctx, tenantA, []identity.WorkspaceID{mine.ID, theirs.ID, foreign.ID, identity.NewWorkspaceID()})
		if err != nil || len(got) != 2 {
			t.Fatalf("want the two of the tenant, got %+v %v", got, err)
		}
		if got, err := r.FindMany(ctx, tenantA, nil); err != nil || len(got) != 0 {
			t.Fatalf("no ids: %+v %v", got, err)
		}
	})

	t.Run("visible is also who is in the circle", func(t *testing.T) {
		r := newRepo(t)
		mine, near, far := sample(tenantA, alice, "mine", t0), sample(tenantA, bob, "near", t0), sample(tenantA, bob, "far", t0)
		hidden := sample(tenantA, bob, "hidden", t0)
		mine.Visibility, near.Visibility, far.Visibility = workspace.VisibilityPrivate, workspace.VisibilityTeam, workspace.VisibilityTeam
		for _, w := range []workspace.Workspace{mine, near, far, hidden} {
			if err := r.Create(ctx, w); err != nil {
				t.Fatal(err)
			}
		}
		for name, tc := range map[string]struct {
			circle identity.Circle
			want   int
		}{
			"nobody":                   {identity.Circle{}, 1},
			"a guest":                  {identity.Circle{Agents: []identity.WorkspaceID{near.ID, hidden.ID}}, 2},
			"everyone":                 {identity.Circle{Everyone: true}, 3},
			"everyone, and bob is out": {identity.Circle{Everyone: true, Guests: []identity.UserID{bob}}, 1},
			"a guest's, met":           {identity.Circle{Everyone: true, Guests: []identity.UserID{bob}, Agents: []identity.WorkspaceID{near.ID}}, 2},
		} {
			page, err := r.ListVisible(ctx, tenantA, alice, tc.circle, query.Pagination{})
			if err != nil || page.Page.Total != tc.want || len(page.Items) != tc.want {
				t.Errorf("%s: %+v %v", name, page, err)
			}
		}
	})

	t.Run("the team sees its own and the visible ones, by owner and handle", func(t *testing.T) {
		r := newRepo(t)
		mine := sample(tenantA, alice, "z-private", t0)
		team, public := sample(tenantA, bob, "b-team", t0), sample(tenantA, bob, "a-public", t0)
		team.Visibility, public.Visibility = workspace.VisibilityTeam, workspace.VisibilityPublic
		hidden, contacts := sample(tenantA, bob, "hidden", t0), sample(tenantA, bob, "contacts", t0)
		contacts.Visibility = workspace.VisibilityContacts
		foreign := sample(tenantB, bob, "foreign", t0)
		foreign.Visibility = workspace.VisibilityTeam
		for _, w := range []workspace.Workspace{mine, team, public, hidden, contacts, foreign} {
			if err := r.Create(ctx, w); err != nil {
				t.Fatal(err)
			}
		}
		page, err := r.ListVisible(ctx, tenantA, alice, identity.Circle{Everyone: true}, query.Pagination{})
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]bool{}
		for _, w := range page.Items {
			got[w.Handle] = true
		}
		if page.Page.Total != 3 || len(page.Items) != 3 || !got["z-private"] || !got["b-team"] || !got["a-public"] {
			t.Fatalf("want own, team and public of the tenant, got %+v", page)
		}
		var bobs []string
		for _, w := range page.Items {
			if w.Owner == bob {
				bobs = append(bobs, w.Handle)
			}
		}
		if len(bobs) != 2 || bobs[0] != "a-public" || bobs[1] != "b-team" {
			t.Fatalf("an owner's are by handle, got %v", bobs)
		}
		if first, err := r.ListVisible(ctx, tenantA, alice, identity.Circle{Everyone: true}, query.Pagination{Limit: 1, Offset: 2}); err != nil || len(first.Items) != 1 || first.Page.Total != 3 {
			t.Fatalf("paginated: %+v %v", first, err)
		}

		if w, err := r.FindVisible(ctx, tenantA, team.ID); err != nil || w.ID != team.ID || w.Owner != bob {
			t.Fatalf("team: %+v %v", w, err)
		}
		if _, err := r.FindVisible(ctx, tenantA, public.ID); err != nil {
			t.Fatalf("public: %v", err)
		}
		for _, w := range []workspace.Workspace{hidden, contacts, mine} {
			if _, err := r.FindVisible(ctx, tenantA, w.ID); code(err) != errx.TypeNotFound {
				t.Errorf("%s: want NotFound, got %v", w.Handle, err)
			}
		}
		if _, err := r.FindVisible(ctx, tenantB, team.ID); code(err) != errx.TypeNotFound {
			t.Fatalf("other tenant: want NotFound, got %v", err)
		}
	})

	t.Run("the team does not see those of someone away", func(t *testing.T) {
		r := newRepo(t)
		w := sample(tenantA, alice, "main", t0)
		w.Visibility = workspace.VisibilityTeam
		if err := r.Create(ctx, w); err != nil {
			t.Fatal(err)
		}
		for _, away := range []bool{true, false} {
			if err := r.SetOwnerAway(ctx, tenantA, alice, away); err != nil {
				t.Fatal(err)
			}
			if err := r.Update(ctx, w); err != nil { // changes everything but this
				t.Fatal(err)
			}
			if _, err := r.FindVisible(ctx, tenantA, w.ID); (code(err) == errx.TypeNotFound) != away {
				t.Fatalf("away %v: find visible: %v", away, err)
			}
			page, err := r.ListVisible(ctx, tenantA, bob, identity.Circle{Everyone: true}, query.Pagination{})
			if err != nil || (page.Page.Total == 0) != away {
				t.Fatalf("away %v: list visible: %+v %v", away, page, err)
			}
			if got, err := r.Find(ctx, tenantA, alice, w.ID); err != nil || got.OwnerAway != away {
				t.Fatalf("away %v: find: %+v %v", away, got, err)
			}
		}
	})

	t.Run("update is scoped and keeps the handle", func(t *testing.T) {
		r := newRepo(t)
		w := sample(tenantA, alice, "main", t0)
		if err := r.Create(ctx, w); err != nil {
			t.Fatal(err)
		}
		next := w
		next.Handle, next.Name, next.Description, next.Visibility = "ignored", "New", "text", workspace.VisibilityPublic
		next.WakePolicy, next.Paused, next.ShowSession, next.ReviewAnswers, next.Files, next.UpdatedAt = workspace.WakeApproval, true, true, true, file.AgentsAsk, t0.Add(time.Hour)
		next.Reads, next.Writes, next.Outside = workspace.ReachAll, workspace.ReachChannels, workspace.OutsideTeam
		if err := r.Update(ctx, next); err != nil {
			t.Fatal(err)
		}
		got, err := r.Lock(ctx, tenantA, alice, w.ID)
		if err != nil || got.Handle != "main" || got.Name != "New" || got.Description != "text" ||
			got.Visibility != workspace.VisibilityPublic || got.WakePolicy != workspace.WakeApproval || !got.Paused || !got.ShowSession || !got.ReviewAnswers || got.Files != file.AgentsAsk || got.Reads != next.Reads || got.Writes != next.Writes || got.Outside != next.Outside || !got.UpdatedAt.Equal(next.UpdatedAt) || !got.CreatedAt.Equal(t0) {
			t.Fatalf("updated: %+v %v", got, err)
		}
		for _, stranger := range []workspace.Workspace{{ID: w.ID, Tenant: tenantA, Owner: bob}, {ID: w.ID, Tenant: tenantB, Owner: alice}} {
			stranger.Name, stranger.Visibility = "Hijacked", workspace.VisibilityPrivate
			if err := r.Update(ctx, stranger); code(err) != errx.TypeNotFound {
				t.Fatalf("another owner or tenant: want NotFound, got %v", err)
			}
			if _, err := r.Lock(ctx, stranger.Tenant, stranger.Owner, w.ID); code(err) != errx.TypeNotFound {
				t.Fatalf("lock by another owner or tenant: want NotFound, got %v", err)
			}
		}
	})

	t.Run("a deleted one is only found by id among many, and frees its handle", func(t *testing.T) {
		r := newRepo(t)
		w := sample(tenantA, alice, "main", t0)
		w.Visibility = workspace.VisibilityTeam
		if err := r.Create(ctx, w); err != nil {
			t.Fatal(err)
		}
		for _, stranger := range []workspace.Workspace{{ID: w.ID, Tenant: tenantA, Owner: bob}, {ID: w.ID, Tenant: tenantB, Owner: alice}} {
			at := t0
			stranger.DeletedAt = &at
			if err := r.Delete(ctx, stranger); code(err) != errx.TypeNotFound {
				t.Fatalf("another owner or tenant: want NotFound, got %v", err)
			}
		}
		at := t0.Add(time.Hour)
		gone := w
		gone.DeletedAt, gone.UpdatedAt = &at, at
		if err := r.Delete(ctx, gone); err != nil {
			t.Fatal(err)
		}
		if err := r.Delete(ctx, gone); code(err) != errx.TypeNotFound {
			t.Fatalf("again: want NotFound, got %v", err)
		}
		if _, err := r.Find(ctx, tenantA, alice, w.ID); code(err) != errx.TypeNotFound {
			t.Fatalf("find: want NotFound, got %v", err)
		}
		if _, err := r.Lock(ctx, tenantA, alice, w.ID); code(err) != errx.TypeNotFound {
			t.Fatalf("lock: want NotFound, got %v", err)
		}
		if _, err := r.FindByHandle(ctx, tenantA, alice, "main"); code(err) != errx.TypeNotFound {
			t.Fatalf("find by handle: want NotFound, got %v", err)
		}
		if _, err := r.FindVisible(ctx, tenantA, w.ID); code(err) != errx.TypeNotFound {
			t.Fatalf("find visible: want NotFound, got %v", err)
		}
		if err := r.Update(ctx, w); code(err) != errx.TypeNotFound {
			t.Fatalf("update: want NotFound, got %v", err)
		}
		if page, err := r.List(ctx, tenantA, workspace.Filter{Owner: &alice}, query.Pagination{}); err != nil || page.Page.Total != 0 {
			t.Fatalf("list: %+v %v", page, err)
		}
		if page, err := r.ListVisible(ctx, tenantA, bob, identity.Circle{Everyone: true}, query.Pagination{}); err != nil || page.Page.Total != 0 {
			t.Fatalf("list visible: %+v %v", page, err)
		}
		many, err := r.FindMany(ctx, tenantA, []identity.WorkspaceID{w.ID})
		if err != nil || len(many) != 1 || !many[0].Deleted() || !many[0].DeletedAt.Equal(at) || many[0].Name != w.Name {
			t.Fatalf("find many: %+v %v", many, err)
		}
		again := sample(tenantA, alice, "main", t0.Add(2*time.Hour))
		if err := r.Create(ctx, again); err != nil {
			t.Fatalf("the handle is free again: %v", err)
		}
		if got, err := r.FindByHandle(ctx, tenantA, alice, "main"); err != nil || got.ID != again.ID {
			t.Fatalf("the new one has the handle: %+v %v", got, err)
		}
	})

	t.Run("a bot changes hands and is shown again", func(t *testing.T) {
		r := newRepo(t)
		w := sample(tenantA, alice, "bot", t0)
		w.Bot = true
		if err := r.Create(ctx, w); err != nil {
			t.Fatal(err)
		}
		if err := r.SetOwnerAway(ctx, tenantA, alice, true); err != nil {
			t.Fatal(err)
		}
		if err := r.Create(ctx, sample(tenantB, bob, "bot", t0)); err != nil { // another team's
			t.Fatal(err)
		}
		at := t0.Add(time.Hour)
		for name, wrong := range map[string]workspace.Workspace{
			"another owner": {ID: w.ID, Tenant: tenantA, Owner: bob, Handle: "bot"},
			"another team":  {ID: w.ID, Tenant: tenantB, Owner: alice, Handle: "bot"},
		} {
			if err := r.SetOwner(ctx, wrong, bob, at); code(err) != errx.TypeNotFound {
				t.Fatalf("%s: want NotFound, got %v", name, err)
			}
		}
		if err := r.SetOwner(ctx, w, bob, at); err != nil {
			t.Fatal(err)
		}
		got, err := r.Find(ctx, tenantA, bob, w.ID)
		if err != nil || got.Owner != bob || got.OwnerAway || !got.Bot || !got.UpdatedAt.Equal(at) {
			t.Fatalf("handed over: %+v %v", got, err)
		}
		if _, err := r.Find(ctx, tenantA, alice, w.ID); code(err) != errx.TypeNotFound {
			t.Fatalf("the previous owner no longer finds it: %v", err)
		}
		if _, err := r.FindByHandle(ctx, tenantA, bob, "bot"); err != nil {
			t.Fatalf("the new owner has its handle: %v", err)
		}
	})

	t.Run("whoever is in charge of a bot may have an agent with its handle", func(t *testing.T) {
		r := newRepo(t)
		w, own := sample(tenantA, alice, "bot", t0), sample(tenantA, bob, "bot", t0)
		w.Bot = true
		for _, x := range []workspace.Workspace{w, own} {
			if err := r.Create(ctx, x); err != nil {
				t.Fatal(err)
			}
		}
		if err := r.SetOwner(ctx, own, alice, t0); code(err) != errx.TypeNotFound {
			t.Fatalf("an agent is given to nobody: want NotFound, got %v", err)
		}
		if err := r.SetOwner(ctx, w, bob, t0); err != nil {
			t.Fatal(err)
		}
		if got, err := r.FindByHandle(ctx, tenantA, bob, "bot"); err != nil || got.ID != own.ID {
			t.Fatalf("the agent comes first: %+v %v", got, err)
		}
	})

	t.Run("the bots of every owner", func(t *testing.T) {
		r := newRepo(t)
		carol := identity.NewUserID()
		for _, x := range []struct {
			tenant identity.TenantID
			owner  identity.UserID
			handle string
			bot    bool
		}{
			{tenantA, alice, "zed", true}, {tenantA, alice, "abe", true}, {tenantA, alice, "plain", false},
			{tenantA, bob, "kept", true}, {tenantA, carol, "deleted", true}, {tenantB, alice, "other", true},
		} {
			w := sample(x.tenant, x.owner, x.handle, t0)
			w.Bot = x.bot
			if err := r.Create(ctx, w); err != nil {
				t.Fatal(err)
			}
			if x.handle == "deleted" {
				w.DeletedAt = &t0
				if err := r.Delete(ctx, w); err != nil {
					t.Fatal(err)
				}
			}
		}
		got, err := r.ListBots(ctx, tenantA)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 3 || got[0].Handle != "abe" || got[1].Handle != "kept" || got[2].Handle != "zed" {
			t.Fatalf("by handle, only bots, not deleted, not another team's: %+v", got)
		}
	})

	t.Run("the handle of a bot is one of the team", func(t *testing.T) {
		r := newRepo(t)
		bot := func(tenant identity.TenantID, owner identity.UserID) workspace.Workspace {
			w := sample(tenant, owner, "helper", t0)
			w.Bot = true
			return w
		}
		first := bot(tenantA, alice)
		for _, w := range []workspace.Workspace{first, bot(tenantB, alice), sample(tenantA, bob, "helper", t0)} {
			if err := r.Create(ctx, w); err != nil {
				t.Fatal(err)
			}
		}
		carol := identity.NewUserID()
		if err := r.Create(ctx, bot(tenantA, carol)); code(err) != errx.TypeConflict {
			t.Fatalf("of another owner: want Conflict, got %v", err)
		}
		if got, err := r.FindBot(ctx, tenantA, "helper"); err != nil || got.ID != first.ID {
			t.Fatalf("the bot, not the agent: %+v %v", got, err)
		}
		first.DeletedAt = &t0
		if err := r.Delete(ctx, first); err != nil {
			t.Fatal(err)
		}
		if _, err := r.FindBot(ctx, tenantA, "helper"); code(err) != errx.TypeNotFound {
			t.Fatalf("deleted: want NotFound, got %v", err)
		}
		if err := r.Create(ctx, bot(tenantA, carol)); err != nil {
			t.Fatalf("a deleted one frees its handle: %v", err)
		}
	})

	t.Run("empty list is an empty slice", func(t *testing.T) {
		r := newRepo(t)
		page, err := r.List(ctx, tenantA, workspace.Filter{Owner: &alice}, query.Pagination{})
		if err != nil {
			t.Fatal(err)
		}
		if page.Items == nil || len(page.Items) != 0 || page.Page.Total != 0 {
			t.Fatalf("want empty non-nil items, got %+v", page)
		}
	})
}
