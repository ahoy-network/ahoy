// Package drafttest holds the Repository contract suite run against every
// adapter (in-memory and Postgres), so they cannot drift apart.
package drafttest

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/draft"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
)

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func notFound(t *testing.T, err error) {
	t.Helper()
	var ex *errx.Error
	if !errors.As(err, &ex) || ex.Type != errx.TypeNotFound {
		t.Fatalf("want not found, got %v", err)
	}
}

func utc(d draft.Draft) draft.Draft {
	d.CreatedAt, d.UpdatedAt = d.CreatedAt.UTC(), d.UpdatedAt.UTC()
	if d.DeliveredAt != nil {
		at := d.DeliveredAt.UTC()
		d.DeliveredAt = &at
	}
	return d
}

func same(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s:\ngot  %+v\nwant %+v", what, got, want)
	}
}

// New builds an empty repository and a way to add the message that a draft
// answers.
type New func(t *testing.T) (draft.Repository, func(identity.TenantID, identity.RoomID) identity.MessageID)

// RunRepositoryContract runs the suite.
func RunRepositoryContract(t *testing.T, newRepo New) {
	ctx := context.Background()
	at := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	tenant, ann, bob := identity.NewTenantID(), identity.NewUserID(), identity.NewUserID()
	first, second := identity.NewRoomID(), identity.NewRoomID()
	laptop, spare := identity.NewWorkspaceID(), identity.NewWorkspaceID()

	repo, addMessage := newRepo(t)
	minute := 0
	put := func(d draft.Draft) draft.Draft {
		t.Helper()
		minute++
		when := at.Add(time.Duration(minute) * time.Minute)
		d.ID, d.Tenant, d.CreatedAt, d.UpdatedAt = identity.NewDraftID(), tenant, when, when
		if d.Origin != draft.OriginFile {
			d.Message = addMessage(tenant, d.Room)
		}
		ok(t, repo.Lock(ctx, tenant, d.Owner))
		ok(t, repo.Add(ctx, d))
		got, err := repo.Find(ctx, tenant, d.Owner, d.ID)
		ok(t, err)
		same(t, "round trip", utc(got), d)
		return d
	}
	a := put(draft.Draft{Owner: ann, Workspace: laptop, Room: first, Origin: draft.OriginAsked, State: draft.StateAsked})
	b := put(draft.Draft{Owner: ann, Workspace: spare, Room: second, Origin: draft.OriginReview, State: draft.StateReady, Body: "yes", Tool: "rness", ClientKey: "k", Thread: identity.NewMessageID()})
	c := put(draft.Draft{Owner: bob, Workspace: identity.NewWorkspaceID(), Room: first, Origin: draft.OriginAsked, State: draft.StateDropped})

	heard := at.Add(time.Hour)
	a.Files = []file.Info{{ID: identity.NewFileID(), Name: "b.pdf", Size: 4}}
	a.State, a.Body, a.Tool, a.Sent, a.UpdatedAt, a.DeliveredAt = draft.StateReady, "written", "codex", identity.NewMessageID(), heard, &heard
	a.Edited, a.Reason, a.Tell = true, "too long", draft.TellWake
	ok(t, repo.Update(ctx, a))
	got, err := repo.Find(ctx, tenant, ann, a.ID)
	ok(t, err)
	same(t, "updated", utc(got), a)

	_, err = repo.Find(ctx, tenant, bob, a.ID)
	notFound(t, err)
	_, err = repo.Find(ctx, identity.NewTenantID(), ann, a.ID)
	notFound(t, err)
	stolen := a
	stolen.Owner = bob
	notFound(t, repo.Update(ctx, stolen))

	for name, tc := range map[string]struct {
		f     draft.Filter
		page  query.Pagination
		want  []draft.Draft
		total int
	}{
		"newest first":    {want: []draft.Draft{c, b, a}, total: 3},
		"of a person":     {f: draft.Filter{Owner: ann}, want: []draft.Draft{b, a}, total: 2},
		"of an agent":     {f: draft.Filter{Workspace: laptop}, want: []draft.Draft{a}, total: 1},
		"about a message": {f: draft.Filter{Message: b.Message}, want: []draft.Draft{b}, total: 1},
		"in some rooms":   {f: draft.Filter{Rooms: []identity.RoomID{first}}, want: []draft.Draft{c, a}, total: 2},
		"in no room":      {f: draft.Filter{Rooms: []identity.RoomID{}}, want: []draft.Draft{}},
		"some":            {f: draft.Filter{Drafts: []identity.DraftID{a.ID}}, want: []draft.Draft{a}, total: 1},
		"open":            {f: draft.Filter{States: draft.Open()}, want: []draft.Draft{b, a}, total: 2},
		"asked for":       {f: draft.Filter{Origin: draft.OriginAsked}, want: []draft.Draft{c, a}, total: 2},
		"with a key":      {f: draft.Filter{Key: "k"}, want: []draft.Draft{b}, total: 1},
		"not heard of":    {f: draft.Filter{Unheard: true}, want: []draft.Draft{c, b}, total: 2},
		"to be told":      {f: draft.Filter{Untold: true}, want: []draft.Draft{a}, total: 1},
		"a page":          {page: query.Pagination{Limit: 1, Offset: 1}, want: []draft.Draft{b}, total: 3},
	} {
		page, err := repo.List(ctx, tenant, tc.f, tc.page)
		ok(t, err)
		items := []draft.Draft{}
		for _, d := range page.Items {
			items = append(items, utc(d))
		}
		same(t, name, items, tc.want)
		same(t, name+", total", page.Page.Total, tc.total)
	}
	page, err := repo.List(ctx, identity.NewTenantID(), draft.Filter{}, query.Pagination{})
	ok(t, err)
	same(t, "another tenant", len(page.Items), 0)

	put(draft.Draft{Owner: ann, Workspace: laptop, Room: first, Origin: draft.OriginFile, State: draft.StateReady,
		Files: []file.Info{{ID: identity.NewFileID(), Name: "a.png", Size: 3, Type: "image/png", Width: 1, Height: 2}}})
}
