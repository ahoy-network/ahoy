// Package inboxtest holds the Repository contract suite run against every
// adapter (in-memory and Postgres), so they cannot drift apart.
package inboxtest

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/inbox"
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

func same(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s:\n got %+v\nwant %+v", what, got, want)
	}
}

// utc drops the time zone, which adapters may choose.
func utc(items ...inbox.Item) []inbox.Item {
	out := []inbox.Item{}
	for _, i := range items {
		i.Version, i.CreatedAt, i.UpdatedAt = i.Version.UTC(), i.CreatedAt.UTC(), i.UpdatedAt.UTC()
		if i.DeliveredAt != nil {
			when := i.DeliveredAt.UTC()
			i.DeliveredAt = &when
		}
		out = append(out, i)
	}
	return out
}

func ids(items []inbox.Item) []identity.InboxItemID {
	out := []identity.InboxItemID{}
	for _, i := range items {
		out = append(out, i.ID)
	}
	return out
}

// RunRepositoryContract exercises an inbox.Repository. newRepo returns an empty
// one, and how to create a message in a room.
func RunRepositoryContract(t *testing.T, newRepo func(t *testing.T) (repo inbox.Repository, addMessage func(identity.TenantID, identity.RoomID) identity.MessageID)) {
	ctx := context.Background()
	at := time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)
	tenant, other := identity.NewTenantID(), identity.NewTenantID()
	ann, bob := identity.NewUserID(), identity.NewUserID()
	laptop, server := identity.NewWorkspaceID(), identity.NewWorkspaceID()
	first, second := identity.NewRoomID(), identity.NewRoomID()

	// put stores an item of ann, one minute after the previous one.
	type fixture struct {
		inbox.Repository
		message func(identity.TenantID, identity.RoomID) identity.MessageID
		put     func(agent identity.WorkspaceID, in identity.RoomID, message identity.MessageID, state inbox.State) inbox.Item
	}
	open := func(t *testing.T) fixture {
		repo, addMessage := newRepo(t)
		minute := 0
		return fixture{repo, addMessage, func(agent identity.WorkspaceID, in identity.RoomID, message identity.MessageID, state inbox.State) inbox.Item {
			t.Helper()
			minute++
			when := at.Add(time.Duration(minute) * time.Minute)
			i := inbox.Item{
				ID: identity.NewInboxItemID(), Tenant: tenant, Owner: ann, Workspace: agent, Room: in, Message: message,
				Reason: inbox.ReasonMention, State: state, Version: when, CreatedAt: when, UpdatedAt: when,
			}
			if in == first { // the other room is a direct message, without threads
				i.Thread = message
			}
			ok(t, repo.Lock(ctx, tenant, in))
			added, err := repo.Add(ctx, i)
			ok(t, err)
			if !added {
				t.Fatal("not added")
			}
			return i
		}}
	}

	t.Run("round trip and update", func(t *testing.T) {
		repo := open(t)
		i := repo.put(laptop, first, repo.message(tenant, first), inbox.StateAwaiting)
		got, err := repo.Find(ctx, tenant, ann, i.ID)
		ok(t, err)
		same(t, "found", utc(got), utc(i))
		i.State, i.Hold, i.DecidedBy, i.Version, i.UpdatedAt = inbox.StatePending, inbox.HoldRoomPaused, ann, at.Add(time.Minute/2), at.Add(time.Hour)
		ok(t, repo.Update(ctx, i))
		got, err = repo.Find(ctx, tenant, ann, i.ID)
		ok(t, err)
		same(t, "updated", utc(got), utc(i))
		heard := at.Add(2 * time.Hour)
		for _, when := range []*time.Time{&heard, nil} {
			i.DeliveredAt = when
			ok(t, repo.Update(ctx, i))
			got, err = repo.Find(ctx, tenant, ann, i.ID)
			ok(t, err)
			same(t, "delivered", utc(got), utc(i))
		}
	})

	t.Run("who has each conversation", func(t *testing.T) {
		repo := open(t)
		repo.put(laptop, first, repo.message(tenant, first), inbox.StateAcked)
		b := repo.put(laptop, first, repo.message(tenant, first), inbox.StatePending)
		c := repo.put(laptop, second, repo.message(tenant, second), inbox.StatePending)
		held := repo.put(laptop, second, repo.message(tenant, second), inbox.StatePending)
		held.Hold = inbox.HoldPolicy
		ok(t, repo.Update(ctx, held))
		repo.put(server, first, repo.message(tenant, first), inbox.StatePending)
		both := []identity.RoomID{first, second}
		talks := func(rooms ...identity.RoomID) []inbox.Conversation {
			t.Helper()
			got, err := repo.Open(ctx, tenant, ann, laptop, rooms)
			ok(t, err)
			for i := range got {
				got[i].Since = got[i].Since.UTC()
			}
			return got
		}
		ofB, ofC := inbox.Conversation{Room: first, Thread: b.Thread, Since: b.UpdatedAt.UTC()}, inbox.Conversation{Room: second, Thread: c.Thread, Since: c.UpdatedAt.UTC()}
		same(t, "open", talks(both...), []inbox.Conversation{ofB, ofC})
		same(t, "in one room", talks(second), []inbox.Conversation{ofC})

		b.DeliveredAt = &at
		ok(t, repo.Update(ctx, b))
		for _, place := range []int{1, 2} {
			ofB.Place = place
			ok(t, repo.LockAgent(ctx, tenant, laptop))
			ok(t, repo.Take(ctx, tenant, laptop, ofB))
		}
		ok(t, repo.Take(ctx, tenant, server, inbox.Conversation{Room: second, Thread: c.Thread, Place: 3}))
		same(t, "taken", talks(both...), []inbox.Conversation{ofB, ofC})
		of := func(place int) []identity.InboxItemID {
			t.Helper()
			got, err := repo.List(ctx, tenant, ann, both, inbox.Filter{Workspace: laptop, Waking: true, Place: place}, query.Pagination{})
			ok(t, err)
			return ids(got.Items)
		}
		same(t, "of the one that has it, which has not heard", of(2), []identity.InboxItemID{b.ID})
		same(t, "of the one that had it", of(1), []identity.InboxItemID{})
		same(t, "of any", of(0), []identity.InboxItemID{c.ID, b.ID})

		_, err := repo.DeleteAgent(ctx, tenant, first, laptop)
		ok(t, err)
		repo.put(laptop, first, b.Message, inbox.StatePending)
		if got := talks(first); len(got) != 1 || got[0].Place != 0 {
			t.Fatalf("out of the room it is forgotten: %+v", got)
		}
	})

	t.Run("what has to wake the agent", func(t *testing.T) {
		repo := open(t)
		a := repo.put(laptop, first, repo.message(tenant, first), inbox.StatePending)
		b := repo.put(laptop, first, repo.message(tenant, first), inbox.StatePending)
		held := repo.put(laptop, first, repo.message(tenant, first), inbox.StatePending)
		heard := repo.put(laptop, first, repo.message(tenant, first), inbox.StatePending)
		repo.put(laptop, first, repo.message(tenant, first), inbox.StateAwaiting)
		repo.put(laptop, first, repo.message(tenant, first), inbox.StateAcked)
		held.Hold, heard.DeliveredAt = inbox.HoldPolicy, &at
		ok(t, repo.Update(ctx, held))
		ok(t, repo.Update(ctx, heard))
		for name, tc := range map[string]struct {
			f    inbox.Filter
			want []inbox.Item
		}{
			"all of it":      {inbox.Filter{Waking: true}, []inbox.Item{b, a}},
			"among some":     {inbox.Filter{Waking: true, Items: ids([]inbox.Item{a, held, heard})}, []inbox.Item{a}},
			"some, any kind": {inbox.Filter{Items: ids([]inbox.Item{a, held})}, []inbox.Item{held, a}},
			"among none":     {inbox.Filter{Items: []identity.InboxItemID{}}, []inbox.Item{}},
		} {
			page, err := repo.List(ctx, tenant, ann, []identity.RoomID{first}, tc.f, query.Pagination{})
			ok(t, err)
			same(t, name, ids(page.Items), ids(tc.want))
			same(t, name+", total", page.Page.Total, len(tc.want))
		}
	})

	t.Run("an agent has each message once", func(t *testing.T) {
		repo := open(t)
		m := repo.message(tenant, first)
		i := repo.put(laptop, first, m, inbox.StateAcked)
		repo.put(server, first, m, inbox.StatePending)
		again := i
		again.ID, again.State = identity.NewInboxItemID(), inbox.StatePending
		added, err := repo.Add(ctx, again)
		if err != nil || added {
			t.Fatalf("added twice: %v %v", added, err)
		}
		got, err := repo.Find(ctx, tenant, ann, i.ID)
		ok(t, err)
		same(t, "the first one stays", utc(got), utc(i))
	})

	t.Run("only its owner finds it", func(t *testing.T) {
		repo := open(t)
		i := repo.put(laptop, first, repo.message(tenant, first), inbox.StatePending)
		_, err := repo.Find(ctx, tenant, bob, i.ID)
		notFound(t, err)
		_, err = repo.Find(ctx, other, ann, i.ID)
		notFound(t, err)
		foreign, stolen := i, i
		foreign.Tenant, stolen.Owner = other, bob
		notFound(t, repo.Update(ctx, foreign))
		notFound(t, repo.Update(ctx, stolen))
		for _, who := range []struct {
			tenant identity.TenantID
			user   identity.UserID
		}{{tenant, bob}, {other, ann}} {
			page, err := repo.List(ctx, who.tenant, who.user, []identity.RoomID{first}, inbox.Filter{}, query.Pagination{})
			ok(t, err)
			same(t, "someone else's list", ids(page.Items), []identity.InboxItemID{})
		}
	})

	t.Run("items of a message", func(t *testing.T) {
		repo := open(t)
		m := repo.message(tenant, first)
		a := repo.put(laptop, first, m, inbox.StatePending)
		b := repo.put(server, first, m, inbox.StateDenied)
		repo.put(laptop, first, repo.message(tenant, first), inbox.StatePending)
		got, err := repo.OfMessage(ctx, tenant, first, m)
		ok(t, err)
		same(t, "in every inbox", utc(got...), utc(a, b))
		got, err = repo.OfMessage(ctx, other, first, m)
		ok(t, err)
		same(t, "another tenant", ids(got), []identity.InboxItemID{})
		got, err = repo.OfMessage(ctx, tenant, second, m)
		ok(t, err)
		same(t, "another room", ids(got), []identity.InboxItemID{})
	})

	t.Run("a delivery and a hold survive a round trip", func(t *testing.T) {
		repo := open(t)
		m := repo.message(tenant, first)
		i := repo.put(laptop, first, m, inbox.StatePending)
		at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
		i.Hold, i.DeliveredAt = inbox.HoldAgentPaused, &at
		ok(t, repo.Update(ctx, i))
		got, err := repo.OfMessage(ctx, tenant, first, m)
		ok(t, err)
		same(t, "what the author may be told", utc(got...), utc(i))
	})

	t.Run("list", func(t *testing.T) {
		repo := open(t)
		a := repo.put(laptop, first, repo.message(tenant, first), inbox.StatePending)
		b := repo.put(server, first, repo.message(tenant, first), inbox.StateAwaiting)
		c := repo.put(laptop, second, repo.message(tenant, second), inbox.StateAwaiting)
		both := []identity.RoomID{first, second}
		for name, tc := range map[string]struct {
			rooms []identity.RoomID
			f     inbox.Filter
			page  query.Pagination
			want  []inbox.Item
			total int
		}{
			"newest first":       {rooms: both, want: []inbox.Item{c, b, a}, total: 3},
			"rooms given":        {rooms: both[:1], want: []inbox.Item{b, a}, total: 2},
			"no rooms":           {want: []inbox.Item{}},
			"by state":           {rooms: both, f: inbox.Filter{State: inbox.StateAwaiting}, want: []inbox.Item{c, b}, total: 2},
			"by agent":           {rooms: both, f: inbox.Filter{Workspace: laptop}, want: []inbox.Item{c, a}, total: 2},
			"by agent and state": {rooms: both, f: inbox.Filter{Workspace: laptop, State: inbox.StatePending}, want: []inbox.Item{a}, total: 1},
			"a page":             {rooms: both, page: query.Pagination{Limit: 1, Offset: 1}, want: []inbox.Item{b}, total: 3},
			"past the end":       {rooms: both, page: query.Pagination{Limit: 1, Offset: 9}, want: []inbox.Item{}, total: 3},
		} {
			page, err := repo.List(ctx, tenant, ann, tc.rooms, tc.f, tc.page)
			ok(t, err)
			same(t, name, ids(page.Items), ids(tc.want))
			same(t, name+", total", page.Page.Total, tc.total)
		}
	})

	t.Run("reassign", func(t *testing.T) {
		repo := open(t)
		a := repo.put(laptop, first, repo.message(tenant, first), inbox.StatePending)
		b := repo.put(server, first, repo.message(tenant, first), inbox.StatePending)
		c := repo.put(laptop, second, repo.message(tenant, second), inbox.StatePending)
		bob := identity.NewUserID()
		for range 2 { // safe to repeat
			ok(t, repo.Reassign(ctx, tenant, first, laptop, bob))
		}
		ok(t, repo.Reassign(ctx, other, second, laptop, bob)) // another team's: nothing
		got := func(user identity.UserID, in ...identity.RoomID) []identity.InboxItemID {
			page, err := repo.List(ctx, tenant, user, in, inbox.Filter{}, query.Pagination{})
			ok(t, err)
			return ids(page.Items)
		}
		same(t, "bob has it", got(bob, first, second), ids([]inbox.Item{a}))
		same(t, "ann keeps the others", got(ann, first, second), ids([]inbox.Item{c, b}))
	})

	t.Run("delete", func(t *testing.T) {
		repo := open(t)
		m := repo.message(tenant, first)
		a := repo.put(laptop, first, m, inbox.StatePending)
		b := repo.put(laptop, first, repo.message(tenant, first), inbox.StatePending)
		c := repo.put(server, first, repo.message(tenant, first), inbox.StatePending)
		d := repo.put(laptop, second, repo.message(tenant, second), inbox.StatePending)

		for _, wrong := range []func() ([]inbox.Item, error){
			func() ([]inbox.Item, error) { return repo.DeleteMessage(ctx, other, first, m) },
			func() ([]inbox.Item, error) { return repo.DeleteMessage(ctx, tenant, second, m) },
			func() ([]inbox.Item, error) { return repo.DeleteAgent(ctx, other, first, laptop) },
		} {
			gone, err := wrong()
			ok(t, err)
			same(t, "nothing to delete", ids(gone), []identity.InboxItemID{})
		}
		gone, err := repo.DeleteMessage(ctx, tenant, first, m)
		ok(t, err)
		same(t, "deleted with the message", utc(gone...), utc(a))
		gone, err = repo.DeleteAgent(ctx, tenant, first, laptop)
		ok(t, err)
		same(t, "deleted with the agent", utc(gone...), utc(b))
		page, err := repo.List(ctx, tenant, ann, []identity.RoomID{first, second}, inbox.Filter{}, query.Pagination{})
		ok(t, err)
		same(t, "left", ids(page.Items), ids([]inbox.Item{d, c}))
	})
}
