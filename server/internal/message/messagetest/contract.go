// Package messagetest holds the Repository contract suite run against every
// adapter (in-memory and Postgres), so they cannot drift apart.
package messagetest

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

var at = time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)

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

func bodies(found []message.Message) []string {
	out := []string{}
	for _, m := range found {
		out = append(out, m.Body)
	}
	return out
}

func same(t *testing.T, what string, got any, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s:\n got %+v\nwant %+v", what, got, want)
	}
}

// RunRepositoryContract exercises a message.Repository. newRepo returns an
// empty one, and how to create the room conversations belong to.
func RunRepositoryContract(t *testing.T, newRepo func(t *testing.T) (repo message.Repository, addRoom func(identity.TenantID, identity.RoomID))) {
	ctx := context.Background()
	tenant, other := identity.NewTenantID(), identity.NewTenantID()
	ann, bob := room.Participant{User: identity.NewUserID()}, room.Participant{User: identity.NewUserID()}
	bot := room.Participant{User: ann.User, Workspace: identity.NewWorkspaceID()}

	// say builds the message at a position, one minute after the previous one.
	say := func(in identity.RoomID, seq int64, who room.Participant, body string) message.Message {
		return message.Message{
			ID: identity.NewMessageID(), Tenant: tenant, Room: in, Seq: seq, Rev: seq, Body: body,
			Author: message.Author{Tenant: tenant, Participant: who}, CreatedAt: at.Add(time.Duration(seq) * time.Minute),
		}
	}
	open := func(t *testing.T) (message.Repository, identity.RoomID) {
		repo, addRoom := newRepo(t)
		in := identity.NewRoomID()
		addRoom(tenant, in)
		_, err := repo.Lock(ctx, tenant, in)
		ok(t, err)
		return repo, in
	}

	t.Run("counters", func(t *testing.T) {
		repo, addRoom := newRepo(t)
		in := identity.NewRoomID()
		addRoom(tenant, in)
		empty := message.Stream{Tenant: tenant, Room: in}
		s, err := repo.Stream(ctx, tenant, in)
		ok(t, err)
		same(t, "before anyone speaks", s, empty)
		s, err = repo.Lock(ctx, tenant, in)
		ok(t, err)
		same(t, "first lock", s, empty)
		s.Seq, s.Rev = 3, 7
		ok(t, repo.UpdateStream(ctx, s))
		got, err := repo.Lock(ctx, tenant, in)
		ok(t, err)
		same(t, "after an update", got, s)
		_, err = repo.Lock(ctx, other, in)
		notFound(t, err)
		leaked, err := repo.Stream(ctx, other, in)
		ok(t, err)
		same(t, "another tenant", leaked, message.Stream{Tenant: other, Room: in})
	})

	t.Run("round trip", func(t *testing.T) {
		repo, in := open(t)
		root := say(in, 1, ann, "root")
		ok(t, repo.Add(ctx, root))
		m := say(in, 2, bot, "hi @ann and @ann/laptop")
		m.Thread, m.ClientKey, m.Author.Tool, m.Author.Tenant = root.ID, "k1", "claude-code", other
		m.Mentions = []message.Mention{{Participant: bot, Handle: "ann/laptop"}, {Participant: ann, Handle: "ann"}}
		ok(t, repo.Add(ctx, m))

		check := func(want message.Message) {
			t.Helper()
			got, err := repo.Find(ctx, tenant, in, want.ID)
			ok(t, err)
			for _, x := range []*time.Time{&got.CreatedAt, got.LastReplyAt, got.EditedAt, got.DeletedAt} {
				if x != nil {
					*x = x.UTC()
				}
			}
			same(t, "stored", got, want)
		}
		check(m)
		later := at.Add(time.Hour)
		m.Body, m.Rev, m.EditedAt, m.Mentions = "bye @bob", 3, &later, []message.Mention{{Participant: bob, Handle: "bob"}}
		ok(t, repo.Update(ctx, m))
		check(m)
		root.Replies, root.LastReplyAt, root.Rev = 1, &later, 4
		ok(t, repo.Update(ctx, root))
		check(root)
		m.Body, m.Rev, m.DeletedAt, m.Mentions = "", 5, &later, nil
		ok(t, repo.Update(ctx, m))
		check(m)

		notFound(t, repo.Update(ctx, say(in, 9, ann, "never added")))
		_, err := repo.Find(ctx, other, in, m.ID)
		notFound(t, err)
		_, err = repo.Find(ctx, tenant, identity.NewRoomID(), m.ID)
		notFound(t, err)
	})

	t.Run("find many", func(t *testing.T) {
		repo, in := open(t)
		m := say(in, 1, ann, "hi @ann")
		m.Mentions = []message.Mention{{Participant: ann, Handle: "ann"}}
		ok(t, repo.Add(ctx, m))
		ok(t, repo.Add(ctx, say(in, 2, ann, "another")))
		ids := []identity.MessageID{m.ID, identity.NewMessageID()}
		found, err := repo.FindMany(ctx, tenant, ids)
		ok(t, err)
		same(t, "found", bodies(found), []string{"hi @ann"})
		same(t, "mentions", found[0].Mentions, m.Mentions)
		found, err = repo.FindMany(ctx, other, ids)
		ok(t, err)
		same(t, "another tenant", bodies(found), []string{})
	})

	t.Run("client keys belong to their author", func(t *testing.T) {
		repo, in := open(t)
		mine, its := say(in, 1, ann, "mine"), say(in, 2, bot, "its")
		mine.ClientKey, its.ClientKey = "k", "k"
		ok(t, repo.Add(ctx, mine))
		ok(t, repo.Add(ctx, its))
		ok(t, repo.Add(ctx, say(in, 3, ann, "no key")))
		ok(t, repo.Add(ctx, say(in, 4, ann, "no key either")))
		for _, want := range []message.Message{mine, its} {
			got, err := repo.FindByKey(ctx, tenant, in, want.Author.Participant, "k")
			ok(t, err)
			same(t, "found", got.ID, want.ID)
		}
		_, err := repo.FindByKey(ctx, tenant, in, bob, "k")
		notFound(t, err)
		_, err = repo.FindByKey(ctx, other, in, ann, "k")
		notFound(t, err)
	})

	t.Run("list and changes", func(t *testing.T) {
		repo, in := open(t)
		var root message.Message
		for i, body := range []string{"one", "two", "three", "four"} {
			m := say(in, int64(i+1), ann, body)
			ok(t, repo.Add(ctx, m))
			if body == "two" {
				root = m
			}
		}
		for i, body := range []string{"re one", "re two"} {
			m := say(in, int64(i+5), bob, body)
			m.Thread = root.ID
			ok(t, repo.Add(ctx, m))
		}
		for _, tc := range []struct {
			name string
			r    message.Range
			want []string
			more bool
		}{
			{"the last ones", message.Range{Limit: 2}, []string{"three", "four"}, true},
			{"all, without replies", message.Range{Limit: 4}, []string{"one", "two", "three", "four"}, false},
			{"before", message.Range{Limit: 2, Before: 3}, []string{"one", "two"}, false},
			{"a page in the middle", message.Range{Limit: 1, Before: 4}, []string{"three"}, true},
			{"a thread", message.Range{Limit: 5, Thread: root.ID}, []string{"re one", "re two"}, false},
			{"the end of a thread", message.Range{Limit: 1, Thread: root.ID}, []string{"re two"}, true},
			{"before in a thread", message.Range{Limit: 5, Thread: root.ID, Before: 6}, []string{"re one"}, false},
		} {
			found, more, err := repo.List(ctx, tenant, in, tc.r)
			ok(t, err)
			same(t, tc.name, bodies(found), tc.want)
			same(t, tc.name+": more", more, tc.more)
		}

		root.Rev, root.Body = 7, "two, edited"
		ok(t, repo.Update(ctx, root))
		found, more, err := repo.Changes(ctx, tenant, in, 4, 2)
		ok(t, err)
		same(t, "changes", bodies(found), []string{"re one", "re two"})
		same(t, "more changes", more, true)
		found, more, err = repo.Changes(ctx, tenant, in, 6, 2)
		ok(t, err)
		same(t, "the rest", bodies(found), []string{"two, edited"})
		same(t, "no more", more, false)

		found, _, err = repo.List(ctx, other, in, message.Range{Limit: 9})
		ok(t, err)
		same(t, "another tenant's list", len(found), 0)
		found, _, err = repo.Changes(ctx, other, in, 0, 9)
		ok(t, err)
		same(t, "another tenant's changes", len(found), 0)
	})

	t.Run("unread", func(t *testing.T) {
		repo, addRoom := newRepo(t)
		in, quiet := identity.NewRoomID(), identity.NewRoomID()
		addRoom(tenant, in)
		addRoom(tenant, quiet)
		ok(t, repo.MarkRead(ctx, tenant, quiet, bob.User, 5)) // nobody has spoken: nothing to read
		s, err := repo.Lock(ctx, tenant, in)
		ok(t, err)

		all := []message.Message{
			say(in, 1, ann, "before bob joined"), say(in, 2, ann, "@bob"), say(in, 3, bob, "bob's own"),
			say(in, 4, bot, "from an agent"), say(in, 5, ann, "deleted"), say(in, 6, ann, "@bob/desk, his agent"),
		}
		gone := at.Add(time.Hour)
		all[1].Mentions = []message.Mention{{Participant: bob, Handle: "bob"}}
		all[4].DeletedAt, all[4].Body = &gone, ""
		all[5].Mentions = []message.Mention{{Participant: room.Participant{User: bob.User, Workspace: identity.NewWorkspaceID()}, Handle: "bob/desk"}}
		for _, m := range all {
			ok(t, repo.Add(ctx, m))
		}
		s.Seq, s.Rev = 6, 6
		ok(t, repo.UpdateStream(ctx, s))

		joined := []message.Membership{{Room: in, Since: at.Add(90 * time.Second)}, {Room: quiet, Since: at}}
		check := func(what string, who room.Participant, tn identity.TenantID, want ...message.Unread) {
			t.Helper()
			got, err := repo.Unread(ctx, tn, who.User, joined)
			ok(t, err)
			if len(got) != len(want) || len(want) == 1 && got[0] != want[0] {
				t.Fatalf("%s: got %+v, want %+v", what, got, want)
			}
		}
		check("bob", bob, tenant, message.Unread{Room: in, Messages: 3, Mentions: 1})
		check("ann hears her agent", ann, tenant, message.Unread{Room: in, Messages: 2})
		check("another tenant", bob, other)
		ok(t, repo.MarkRead(ctx, other, in, bob.User, 6))
		ok(t, repo.MarkRead(ctx, tenant, in, bob.User, 4))
		ok(t, repo.MarkRead(ctx, tenant, in, bob.User, 2)) // never goes back
		check("after reading", bob, tenant, message.Unread{Room: in, Messages: 1})
		ok(t, repo.MarkRead(ctx, tenant, in, bob.User, 999)) // never past the end
		check("all read", bob, tenant)
		ok(t, repo.Add(ctx, say(in, 7, ann, "new")))
		check("what comes next", bob, tenant, message.Unread{Room: in, Messages: 1})
		none, err := repo.Unread(ctx, tenant, bob.User, nil)
		ok(t, err)
		same(t, "in no room", len(none), 0)
	})
}
