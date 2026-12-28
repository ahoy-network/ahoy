// Package contextdoctest is the contract every contextdoc.Repository meets.
package contextdoctest

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/contextdoc"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

var at = time.Date(2026, 1, 2, 3, 4, 5, 6000, time.UTC)

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func is(t *testing.T, err error, want errx.Type) {
	t.Helper()
	var ex *errx.Error
	if !errors.As(err, &ex) || ex.Type != want {
		t.Fatalf("got %v, want %s", err, want)
	}
}

func same(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s:\n got %+v\nwant %+v", what, got, want)
	}
}

// utc drops the time zone, which adapters may choose.
func utc(versions ...contextdoc.Version) []contextdoc.Version {
	out := []contextdoc.Version{}
	for _, v := range versions {
		v.CreatedAt = v.CreatedAt.UTC()
		out = append(out, v)
	}
	return out
}

// RunRepositoryContract exercises a contextdoc.Repository. newRepo returns an
// empty one, and how to create the room or workspace of a document.
func RunRepositoryContract(t *testing.T, newRepo func(t *testing.T) (repo contextdoc.Repository, addDoc func(contextdoc.Doc))) {
	ctx := context.Background()
	tenant, other := identity.NewTenantID(), identity.NewTenantID()
	person := contextdoc.Author{Tenant: other, Participant: room.Participant{User: identity.NewUserID()}}
	agent := contextdoc.Author{Tenant: tenant, Tool: "claude", Participant: room.Participant{User: identity.NewUserID(), Workspace: identity.NewWorkspaceID()}}
	write := func(section contextdoc.Section, number int64, body string, by contextdoc.Author) contextdoc.Version {
		return contextdoc.Version{Section: section, Number: number, Body: body, Author: by, CreatedAt: at.Add(time.Duration(number) * time.Minute)}
	}

	for name, docs := range map[string]struct{ doc, neighbour contextdoc.Doc }{
		"room":      {contextdoc.OfRoom(tenant, identity.NewRoomID()), contextdoc.OfRoom(tenant, identity.NewRoomID())},
		"workspace": {contextdoc.OfWorkspace(tenant, identity.NewWorkspaceID()), contextdoc.OfWorkspace(tenant, identity.NewWorkspaceID())},
	} {
		t.Run(name, func(t *testing.T) {
			repo, addDoc := newRepo(t)
			doc, section, second := docs.doc, docs.doc.Sections()[0], docs.doc.Sections()[1]
			addDoc(doc)
			addDoc(docs.neighbour)

			current, err := repo.Current(ctx, doc)
			ok(t, err)
			same(t, "nothing written", len(current), 0)
			for range 2 { // opening a section twice changes nothing
				v, err := repo.Lock(ctx, doc, section)
				ok(t, err)
				same(t, "unwritten", v, contextdoc.Version{Section: section})
			}
			current, err = repo.Current(ctx, doc)
			ok(t, err)
			same(t, "opened, not written", len(current), 0)

			first, next, third := write(section, 1, "one", person), write(section, 2, "", agent), write(section, 3, "one", person)
			next.ApprovedBy, third.RevertedFrom = person.User, 1
			for _, v := range []contextdoc.Version{first, next, third} {
				_, err := repo.Lock(ctx, doc, section)
				ok(t, err)
				ok(t, repo.Add(ctx, doc, v))
			}
			is(t, repo.Add(ctx, doc, write(section, 3, "again", person)), errx.TypeConflict)
			is(t, repo.Add(ctx, doc, write(section, 5, "a gap", person)), errx.TypeConflict)

			_, err = repo.Lock(ctx, doc, second)
			ok(t, err)
			aside := write(second, 1, "aside", person)
			ok(t, repo.Add(ctx, doc, aside))

			locked, err := repo.Lock(ctx, doc, section)
			ok(t, err)
			same(t, "locked", utc(locked), utc(third))
			current, err = repo.Current(ctx, doc)
			ok(t, err)
			bySection := map[contextdoc.Section]contextdoc.Version{}
			for _, v := range utc(current...) {
				bySection[v.Section] = v
			}
			same(t, "current", bySection, map[contextdoc.Section]contextdoc.Version{section: third, second: aside})

			found, err := repo.Find(ctx, doc, section, 2)
			ok(t, err)
			same(t, "found", utc(found), utc(next))
			for _, number := range []int64{-1, 0, 4} {
				_, err = repo.Find(ctx, doc, section, number)
				is(t, err, errx.TypeNotFound)
			}

			page, err := repo.List(ctx, doc, section, query.Pagination{Limit: 2})
			ok(t, err)
			first.Body, next.Body, third.Body = "", "", ""
			same(t, "newest first, without text", utc(page.Items...), []contextdoc.Version{third, next})
			same(t, "page", page.Page, query.Page{Limit: 2, Total: 3})
			page, err = repo.List(ctx, doc, section, query.Pagination{Limit: 2, Offset: 2})
			ok(t, err)
			same(t, "second page", utc(page.Items...), []contextdoc.Version{first})

			stranger := doc
			stranger.Tenant = other
			for what, unrelated := range map[string]contextdoc.Doc{"neighbour": docs.neighbour, "other tenant": stranger} {
				current, err := repo.Current(ctx, unrelated)
				ok(t, err)
				same(t, what+" current", len(current), 0)
				page, err := repo.List(ctx, unrelated, section, query.Pagination{})
				ok(t, err)
				same(t, what+" history", len(page.Items)+page.Page.Total, 0)
				_, err = repo.Find(ctx, unrelated, section, 1)
				is(t, err, errx.TypeNotFound)
			}
		})
	}
	t.Run("proposals", func(t *testing.T) { proposals(t, newRepo) })
}

func proposals(t *testing.T, newRepo func(t *testing.T) (contextdoc.Repository, func(contextdoc.Doc))) {
	ctx, tenant := context.Background(), identity.NewTenantID()
	repo, addDoc := newRepo(t)
	doc, neighbour := contextdoc.OfRoom(tenant, identity.NewRoomID()), contextdoc.OfRoom(tenant, identity.NewRoomID())
	stranger := doc
	stranger.Tenant = identity.NewTenantID()
	addDoc(doc)
	addDoc(neighbour)
	goal, status := contextdoc.SectionGoal, contextdoc.SectionStatus
	laptop, server := identity.NewWorkspaceID(), identity.NewWorkspaceID()
	propose := func(minute int, section contextdoc.Section, by identity.WorkspaceID) contextdoc.Proposal {
		return contextdoc.Proposal{
			ID: identity.NewContextProposalID(), Section: section, Base: 3, Body: "text", State: contextdoc.ProposalPending,
			Author:    contextdoc.Author{Tenant: tenant, Tool: "claude", Participant: room.Participant{User: identity.NewUserID(), Workspace: by}},
			CreatedAt: at.Add(time.Duration(minute) * time.Minute),
		}
	}
	inUTC := func(all ...contextdoc.Proposal) []contextdoc.Proposal {
		out := []contextdoc.Proposal{}
		for _, p := range all {
			p.CreatedAt = p.CreatedAt.UTC()
			if p.DecidedAt != nil {
				decided := p.DecidedAt.UTC()
				p.DecidedAt = &decided
			}
			out = append(out, p)
		}
		return out
	}
	list := func(doc contextdoc.Doc, filter contextdoc.ProposalFilter, page query.Pagination, total int) []contextdoc.Proposal {
		t.Helper()
		found, err := repo.Proposals(ctx, doc, filter, page)
		ok(t, err)
		same(t, "total", found.Page.Total, total)
		return inUTC(found.Items...)
	}

	for _, section := range []contextdoc.Section{goal, status} {
		_, err := repo.Lock(ctx, doc, section)
		ok(t, err)
	}
	late, early, aside := propose(3, goal, laptop), propose(1, goal, server), propose(2, status, laptop)
	for _, p := range []contextdoc.Proposal{late, early, aside} {
		ok(t, repo.AddProposal(ctx, doc, p))
	}
	is(t, repo.AddProposal(ctx, doc, propose(4, goal, laptop)), errx.TypeConflict)

	same(t, "oldest first", list(doc, contextdoc.ProposalFilter{}, query.Pagination{}, 3), []contextdoc.Proposal{early, aside, late})
	same(t, "a page", list(doc, contextdoc.ProposalFilter{}, query.Pagination{Limit: 1, Offset: 1}, 3), []contextdoc.Proposal{aside})
	same(t, "of a section", list(doc, contextdoc.ProposalFilter{Section: goal}, query.Pagination{}, 2), []contextdoc.Proposal{early, late})
	same(t, "of an agent there", list(doc, contextdoc.ProposalFilter{Section: goal, Workspace: laptop}, query.Pagination{}, 1), []contextdoc.Proposal{late})

	decided := at.Add(time.Hour)
	done := late
	done.State, done.Version, done.DecidedBy, done.DecidedAt = contextdoc.ProposalApproved, 4, identity.NewUserID(), &decided
	ok(t, repo.UpdateProposal(ctx, doc, done))
	found, err := repo.FindProposal(ctx, doc, late.ID)
	ok(t, err)
	same(t, "decided", inUTC(found), inUTC(done))
	same(t, "no longer waiting", list(doc, contextdoc.ProposalFilter{}, query.Pagination{}, 2), []contextdoc.Proposal{early, aside})
	next := propose(5, goal, laptop)
	ok(t, repo.AddProposal(ctx, doc, next))

	for _, unrelated := range []contextdoc.Doc{neighbour, stranger} {
		same(t, "elsewhere", list(unrelated, contextdoc.ProposalFilter{}, query.Pagination{}, 0), []contextdoc.Proposal{})
		_, err := repo.FindProposal(ctx, unrelated, early.ID)
		is(t, err, errx.TypeNotFound)
		is(t, repo.UpdateProposal(ctx, unrelated, early), errx.TypeNotFound)
	}
	_, err = repo.FindProposal(ctx, doc, identity.NewContextProposalID())
	is(t, err, errx.TypeNotFound)

	_, err = repo.Lock(ctx, neighbour, goal)
	ok(t, err)
	there := propose(4, goal, laptop)
	ok(t, repo.AddProposal(ctx, neighbour, there))
	pendingIn := func(tenant identity.TenantID, rooms []identity.RoomID, page query.Pagination, total int) []contextdoc.Placed {
		t.Helper()
		found, err := repo.PendingIn(ctx, tenant, rooms, page)
		ok(t, err)
		same(t, "total", found.Page.Total, total)
		out := []contextdoc.Placed{}
		for _, x := range found.Items {
			out = append(out, contextdoc.Placed{Room: x.Room, Proposal: inUTC(x.Proposal)[0]})
		}
		return out
	}
	both := []identity.RoomID{doc.Room, neighbour.Room}
	in := func(d contextdoc.Doc, p contextdoc.Proposal) contextdoc.Placed {
		return contextdoc.Placed{Room: d.Room, Proposal: inUTC(p)[0]}
	}
	same(t, "of the rooms, oldest first", pendingIn(tenant, both, query.Pagination{}, 4),
		[]contextdoc.Placed{in(doc, early), in(doc, aside), in(neighbour, there), in(doc, next)})
	same(t, "a page of them", pendingIn(tenant, both, query.Pagination{Limit: 2, Offset: 1}, 4),
		[]contextdoc.Placed{in(doc, aside), in(neighbour, there)})
	same(t, "of one room", pendingIn(tenant, []identity.RoomID{neighbour.Room}, query.Pagination{}, 1), []contextdoc.Placed{in(neighbour, there)})
	same(t, "of no room", pendingIn(tenant, nil, query.Pagination{}, 0), []contextdoc.Placed{})
	same(t, "of another tenant", pendingIn(stranger.Tenant, both, query.Pagination{}, 0), []contextdoc.Placed{})

	by, err := repo.PendingBy(ctx, tenant, laptop)
	ok(t, err)
	for i := range by {
		by[i].Proposal = inUTC(by[i].Proposal)[0]
	}
	same(t, "of an agent, oldest first", by, []contextdoc.Placed{in(doc, aside), in(neighbour, there), in(doc, next)})
	by, err = repo.PendingBy(ctx, stranger.Tenant, laptop)
	ok(t, err)
	same(t, "of an agent in another tenant", by, []contextdoc.Placed{})

	ok(t, repo.Delete(ctx, doc))
	same(t, "deleted", pendingIn(tenant, both, query.Pagination{}, 1), []contextdoc.Placed{in(neighbour, there)})
	_, err = repo.FindProposal(ctx, doc, early.ID)
	is(t, err, errx.TypeNotFound)
	found, err = repo.FindProposal(ctx, neighbour, there.ID)
	ok(t, err)
	same(t, "the neighbour keeps its own", inUTC(found), inUTC(there))
}
