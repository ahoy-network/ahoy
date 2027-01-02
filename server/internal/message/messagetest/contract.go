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
	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/query"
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
		s.Seq, s.Rev, s.ThreadsAfter = 3, 7, 2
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
		m.PreparedWith, m.Reviewed = identity.NewWorkspaceID(), true
		m.Source, m.Scheduled = "Sentry", true
		m.OutsiderID, m.Via = "519", identity.NewNoticeSourceID()
		m.Outsider, m.Ours, m.Quiet, m.Wait, m.Steer, m.Outside, m.Delivery = "Ana", true, true, 4, true, "Ana Pérez", message.DeliveryWaiting
		m.Files = []file.Info{{ID: identity.NewFileID(), Name: "b.png", Size: 9, Type: "image/png", Width: 2, Height: 3}, {ID: identity.NewFileID(), Name: "a.pdf", Size: 7}}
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
		m.Delivery, m.DeliveryError = message.DeliveryFailed, "blocked"
		ok(t, repo.Update(ctx, m))
		check(m)
		root.Replies, root.LastReplyAt, root.Rev = 1, &later, 4
		ok(t, repo.Update(ctx, root))
		check(root)
		withFile, err := repo.FindByFile(ctx, tenant, m.Files[1].ID)
		ok(t, err)
		same(t, "by its file", withFile.ID, m.ID)
		_, err = repo.FindByFile(ctx, other, m.Files[1].ID)
		notFound(t, err)
		_, err = repo.FindByFile(ctx, tenant, identity.NewFileID())
		notFound(t, err)
		twice := say(in, 50, ann, "again")
		twice.Files = m.Files[:1]
		var ex *errx.Error
		if err := repo.Add(ctx, twice); !errors.As(err, &ex) || ex.Type != errx.TypeConflict {
			t.Fatalf("a file goes in one message: %v", err)
		}
		m.Body, m.Rev, m.DeletedAt, m.Mentions, m.Files = "", 5, &later, nil, nil
		ok(t, repo.Update(ctx, m))
		check(m)

		notFound(t, repo.Update(ctx, say(in, 9, ann, "never added")))
		_, err = repo.Find(ctx, other, in, m.ID)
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

	t.Run("who took part in a thread", func(t *testing.T) {
		repo, in := open(t)
		called, gone, late := identity.NewWorkspaceID(), identity.NewWorkspaceID(), identity.NewWorkspaceID()
		root, reply, deleted, m, after := say(in, 1, ann, "@ann/called"), say(in, 2, bot, "here"), say(in, 3, ann, "@ann/gone"), say(in, 4, bob, "and?"), say(in, 5, bob, "@ann/late")
		mention := func(w identity.WorkspaceID) []message.Mention {
			return []message.Mention{{Participant: room.Participant{User: ann.User, Workspace: w}, Handle: "ann/x"}}
		}
		root.Mentions, deleted.Mentions, after.Mentions = mention(called), mention(gone), mention(late)
		at := deleted.CreatedAt
		deleted.Body, deleted.DeletedAt = "", &at
		for _, x := range []*message.Message{&reply, &deleted, &m, &after} {
			x.Thread = root.ID
		}
		elsewhere := say(in, 6, bob, "another")
		elsewhere.Thread = identity.NewMessageID()
		for _, x := range []message.Message{root, reply, deleted, m, after} {
			ok(t, repo.Add(ctx, x))
		}
		took := func(m message.Message, agents ...identity.WorkspaceID) map[identity.WorkspaceID]bool {
			t.Helper()
			found, err := repo.TookPart(ctx, m, agents)
			ok(t, err)
			out := map[identity.WorkspaceID]bool{}
			for _, a := range found {
				out[a] = true
			}
			return out
		}
		same(t, "before it", took(m, bot.Workspace, called, gone, late), map[identity.WorkspaceID]bool{bot.Workspace: true, called: true})
		same(t, "only the ones asked about", took(m, called), map[identity.WorkspaceID]bool{called: true})
		same(t, "before the answer", took(reply, bot.Workspace, called), map[identity.WorkspaceID]bool{called: true})
		same(t, "another thread", took(elsewhere, bot.Workspace, called), map[identity.WorkspaceID]bool{})
		m.Tenant = other
		same(t, "another tenant", took(m, bot.Workspace, called), map[identity.WorkspaceID]bool{})
	})

	t.Run("who is outside in a thread", func(t *testing.T) {
		repo, in := open(t)
		via, another := identity.NewNoticeSourceID(), identity.NewNoticeSourceID()
		root := say(in, 1, ann, "hi")
		root.Outsider, root.OutsiderID, root.Via = "Ana", "1", via
		ok(t, repo.Add(ctx, root))
		for i, x := range []message.Outsider{{Via: via, ID: "1", Name: "Ana P."}, {Via: via, ID: "2", Name: "Ana"}, {Via: another, ID: "1", Name: "Leo"}, {}} {
			m := say(in, int64(i+2), ann, "more")
			m.Thread, m.Via, m.OutsiderID, m.Outsider = root.ID, x.Via, x.ID, x.Name
			ok(t, repo.Add(ctx, m))
		}
		ours := say(in, 9, ann, "from my phone")
		ours.Thread, ours.Via, ours.OutsiderID, ours.Outsider, ours.Ours = root.ID, via, "3", "Luis", true
		ok(t, repo.Add(ctx, ours))
		got, err := repo.Outsiders(ctx, tenant, root.ID)
		ok(t, err)
		same(t, "outsiders", got, []message.Outsider{{Via: via, ID: "1", Name: "Ana P."}, {Via: via, ID: "2", Name: "Ana"}, {Via: another, ID: "1", Name: "Leo"}})
		got, err = repo.Outsiders(ctx, other, root.ID)
		ok(t, err)
		same(t, "another tenant", len(got), 0)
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
			if body == "three" {
				m.Files = []file.Info{{ID: identity.NewFileID(), Name: "a.png", Size: 9}, {ID: identity.NewFileID(), Name: "b.pdf", Size: 9}}
			}
			ok(t, repo.Add(ctx, m))
			if body == "two" {
				root = m
			}
		}
		for i, body := range []string{"re one", "re two"} {
			m := say(in, int64(i+5), bob, body)
			m.Thread = root.ID
			if body == "re one" {
				m.Files = []file.Info{{ID: identity.NewFileID(), Name: "c.pdf", Size: 9}}
			}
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
			{"with files, in threads too", message.Range{Limit: 5, Files: true}, []string{"three", "re one"}, false},
			{"the last with files", message.Range{Limit: 1, Files: true}, []string{"re one"}, true},
			{"before, with files", message.Range{Limit: 5, Files: true, Before: 5}, []string{"three"}, false},
			{"with files in a thread", message.Range{Limit: 5, Files: true, Thread: root.ID}, []string{"re one"}, false},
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

	t.Run("exchanges", func(t *testing.T) {
		repo, in := open(t)
		desk := room.Participant{User: bob.User, Workspace: identity.NewWorkspaceID()}
		before := []message.Message{say(in, 1, bot, "old question"), say(in, 2, desk, "old answer")}
		asked, alone, byAnn, gone := say(in, 3, desk, "one"), say(in, 5, bot, "two"), say(in, 6, ann, "a person asks"), say(in, 9, bot, "")
		answer, said, late := say(in, 4, bot, "answer"), say(in, 7, bob, "from bob"), say(in, 8, bot, "to ann's")
		answer.Thread, said.Thread, late.Thread = asked.ID, asked.ID, byAnn.ID
		gone.DeletedAt = &gone.CreatedAt
		for _, m := range append(before, asked, answer, alone, byAnn, said, late, gone) {
			ok(t, repo.Add(ctx, m))
		}
		ok(t, repo.UpdateStream(ctx, message.Stream{Tenant: tenant, Room: in, Seq: 9, Rev: 9, ThreadsAfter: 2}))

		when := func(seq int64) time.Time { return at.Add(time.Duration(seq) * time.Minute) }
		want := []message.Exchange{
			{Room: in, Root: byAnn.ID, From: ann, Messages: 2, Answered: true, At: when(6), LastAt: when(8)},
			{Room: in, Root: alone.ID, From: bot, Messages: 1, At: when(5), LastAt: when(5)},
			{Room: in, Root: asked.ID, From: desk, Messages: 3, Answered: true, Unread: true, At: when(3), LastAt: when(7)},
			{Room: in, From: bot, Messages: 2, Answered: true, At: when(2), LastAt: when(2)},
		}
		list := func(tn identity.TenantID, page query.Pagination) ([]message.Exchange, bool) {
			t.Helper()
			got, more, err := repo.Exchanges(ctx, tn, ann.User, []identity.RoomID{in}, page)
			ok(t, err)
			for i := range got {
				got[i].At, got[i].LastAt = got[i].At.UTC(), got[i].LastAt.UTC()
			}
			return got, more
		}
		got, more := list(tenant, query.Pagination{})
		same(t, "all", got, want)
		same(t, "no more", more, false)
		got, more = list(tenant, query.Pagination{Limit: 2, Offset: 1})
		same(t, "a page", got, want[1:3])
		same(t, "more", more, true)
		ok(t, repo.MarkRead(ctx, tenant, in, ann.User, message.Read{Seq: 9}))
		if got, _ = list(tenant, query.Pagination{}); got[2].Unread {
			t.Fatal("it was read")
		}
		if got, _ = list(other, query.Pagination{}); len(got) != 0 {
			t.Fatalf("another tenant: %+v", got)
		}
	})

	t.Run("unread", func(t *testing.T) {
		repo, addRoom := newRepo(t)
		in, quiet := identity.NewRoomID(), identity.NewRoomID()
		addRoom(tenant, in)
		addRoom(tenant, quiet)
		ok(t, repo.MarkRead(ctx, tenant, quiet, bob.User, message.Read{Seq: 5})) // nobody has spoken: nothing to read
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
		ok(t, repo.MarkRead(ctx, other, in, bob.User, message.Read{Seq: 6}))
		ok(t, repo.MarkRead(ctx, tenant, in, bob.User, message.Read{Seq: 4}))
		ok(t, repo.MarkRead(ctx, tenant, in, bob.User, message.Read{Seq: 2})) // never goes back
		check("after reading", bob, tenant, message.Unread{Room: in, Messages: 1})
		for who, want := range map[identity.TenantID]int64{tenant: 4, identity.NewTenantID(): 0} {
			seq, err := repo.ReadUpTo(ctx, who, in, bob.User, identity.MessageID{})
			ok(t, err)
			same(t, "read up to", seq, want)
		}
		seq, err := repo.ReadUpTo(ctx, tenant, in, identity.NewUserID(), identity.MessageID{})
		ok(t, err)
		same(t, "read by someone who never did", seq, int64(0))
		ok(t, repo.MarkRead(ctx, tenant, in, bob.User, message.Read{Seq: 999})) // never past the end
		check("all read", bob, tenant)
		ok(t, repo.Add(ctx, say(in, 7, ann, "new")))
		check("what comes next", bob, tenant, message.Unread{Room: in, Messages: 1})
		notice := say(in, 9, bob, "a notice of a system that bob let in")
		notice.Source = "Sentry"
		ok(t, repo.Add(ctx, notice))
		check("nobody wrote a notice", bob, tenant, message.Unread{Room: in, Messages: 2})
		ok(t, repo.MarkRead(ctx, tenant, in, bob.User, message.Read{Seq: 6}))
		joined[0].OnlyPeople = true
		ok(t, repo.Add(ctx, say(in, 8, bot, "an agent again")))
		check("only what people say", bob, tenant, message.Unread{Room: in, Messages: 2})
		none, err := repo.Unread(ctx, tenant, bob.User, nil)
		ok(t, err)
		same(t, "in no room", len(none), 0)
	})

	t.Run("latest", func(t *testing.T) {
		repo, addRoom := newRepo(t)
		early, late, empty := identity.NewRoomID(), identity.NewRoomID(), identity.NewRoomID()
		for _, in := range []identity.RoomID{early, late, empty} {
			addRoom(tenant, in)
			_, err := repo.Lock(ctx, tenant, in)
			ok(t, err)
		}
		gone := at.Add(time.Hour)
		root, deleted, only := say(early, 1, ann, "first"), say(early, 3, ann, ""), say(empty, 1, ann, "")
		deleted.DeletedAt, only.DeletedAt = &gone, &gone
		reply := say(early, 2, bob, "in a thread")
		reply.Thread = root.ID
		for _, m := range []message.Message{root, reply, deleted, only, say(late, 8, ann, "older"), say(late, 9, bot, "newest")} {
			ok(t, repo.Add(ctx, m))
		}
		got, err := repo.Latest(ctx, tenant, []identity.RoomID{early, late, empty})
		ok(t, err)
		same(t, "the last of each", bodies(got), []string{"newest", "in a thread"})
		got, err = repo.Latest(ctx, other, []identity.RoomID{early, late})
		ok(t, err)
		same(t, "of another tenant", bodies(got), []string{})
		got, err = repo.Latest(ctx, tenant, nil)
		ok(t, err)
		same(t, "in no room", bodies(got), []string{})
	})

	t.Run("threads", func(t *testing.T) {
		repo, addRoom := newRepo(t)
		in, dm := identity.NewRoomID(), identity.NewRoomID()
		carl := room.Participant{User: identity.NewUserID()}
		for _, id := range []identity.RoomID{in, dm} {
			addRoom(tenant, id)
			s, err := repo.Lock(ctx, tenant, id)
			ok(t, err)
			s.Seq, s.Rev = 20, 20
			ok(t, repo.UpdateStream(ctx, s))
		}
		begin := func(in identity.RoomID, seq int64, who room.Participant, body string, replies int, last int64) message.Message {
			m := say(in, seq, who, body)
			when := at.Add(time.Duration(last) * time.Minute)
			if m.Replies = replies; replies > 0 {
				m.LastReplyAt = &when
			}
			return m
		}
		reply := func(root message.Message, seq int64, who room.Participant, body string) message.Message {
			m := say(root.Room, seq, who, body)
			m.Thread = root.ID
			return m
		}
		mine := begin(in, 1, bob, "bob asks", 4, 9)
		called := begin(in, 2, ann, "ann tells", 1, 5)
		theirs := begin(in, 3, ann, "not of bob", 1, 6)
		notice := begin(in, 4, ann, "a system tells", 1, 12)
		notice.Source = "Sentry"
		direct := begin(dm, 1, ann, "in private", 1, 11)
		silent := begin(in, 13, bob, "nobody replied", 0, 0)
		atBob := reply(called, 5, ann, "@bob")
		atBob.Mentions = []message.Mention{{Participant: bob, Handle: "bob"}}
		gone := reply(mine, 10, carl, "")
		when := at.Add(time.Hour)
		gone.DeletedAt = &when
		first, second, third, fourth := reply(mine, 7, ann, "one"), reply(mine, 8, carl, "two"), reply(mine, 9, ann, "three"), reply(mine, 6, bot, "zero")
		for _, m := range []message.Message{mine, called, theirs, notice, direct, silent, atBob, fourth, first, second, third, gone,
			reply(theirs, 11, carl, "between them"), reply(notice, 12, carl, "seen"), reply(direct, 2, ann, "psst")} {
			ok(t, repo.Add(ctx, m))
		}
		rooms := []message.Membership{{Room: in, Since: at}, {Room: dm, Since: at, Direct: true}}
		threads := func(tn identity.TenantID, page query.Pagination) ([]string, bool) {
			t.Helper()
			got, more, err := repo.Activity(ctx, tn, bob.User, rooms, message.ActivityThread, page)
			ok(t, err)
			said := make([]message.Message, len(got))
			for i, a := range got {
				same(t, "what it is", a.Kind, message.ActivityThread)
				said[i] = a.Message
			}
			return bodies(said), more
		}
		got, more := threads(tenant, query.Pagination{})
		same(t, "the ones of bob", got, []string{"a system tells", "in private", "bob asks", "ann tells"})
		same(t, "no more", more, false)
		got, more = threads(tenant, query.Pagination{Limit: 2, Offset: 1})
		same(t, "a page", got, []string{"in private", "bob asks"})
		same(t, "more", more, true)
		got, _ = threads(other, query.Pagination{})
		same(t, "another tenant", len(got), 0)

		sums := func() map[identity.MessageID]message.ThreadSum {
			t.Helper()
			found, err := repo.SumUp(ctx, tenant, bob.User, rooms, []identity.MessageID{mine.ID, theirs.ID, silent.ID, direct.ID})
			ok(t, err)
			out := map[identity.MessageID]message.ThreadSum{}
			for _, x := range found {
				out[x.Root] = x
			}
			return out
		}
		found := sums()
		same(t, "summed up", len(found), 3)
		same(t, "the last of each", found[mine.ID], message.ThreadSum{Root: mine.ID, Last: []identity.MessageID{third.ID, second.ID, fourth.ID}, Unread: 4})
		elsewhere, err := repo.SumUp(ctx, tenant, bob.User, rooms[1:], []identity.MessageID{mine.ID})
		ok(t, err)
		same(t, "of a room that was not given", len(elsewhere), 0)

		unread := func() map[identity.RoomID]message.Unread {
			t.Helper()
			found, err := repo.Unread(ctx, tenant, bob.User, rooms)
			ok(t, err)
			out := map[identity.RoomID]message.Unread{}
			for _, u := range found {
				out[u.Room] = u
			}
			return out
		}
		same(t, "unread", unread(), map[identity.RoomID]message.Unread{
			in: {Room: in, Messages: 3, Threads: 6}, dm: {Room: dm, Messages: 1, Threads: 1},
		})
		ok(t, repo.MarkRead(ctx, tenant, in, bob.User, message.Read{Seq: 20}))
		same(t, "reading the room does not read its threads", unread()[in], message.Unread{Room: in, Threads: 6})
		ok(t, repo.MarkRead(ctx, tenant, in, bob.User, message.Read{Seq: 8, Thread: mine.ID}))
		ok(t, repo.MarkRead(ctx, tenant, in, bob.User, message.Read{Seq: 7, Thread: mine.ID}))
		ok(t, repo.MarkRead(ctx, tenant, dm, bob.User, message.Read{Seq: 20, Thread: mine.ID})) // it is not there
		same(t, "one of its threads", unread()[in].Threads, 3)
		same(t, "and in its sum", sums()[mine.ID].Unread, 1)
		for thread, want := range map[identity.MessageID]int64{mine.ID: 8, called.ID: 0, {}: 20} {
			seq, err := repo.ReadUpTo(ctx, tenant, in, bob.User, thread)
			ok(t, err)
			same(t, "read up to", seq, want)
		}
		ok(t, repo.MarkActivityRead(ctx, other, []identity.RoomID{in, dm}, bob.User))
		ok(t, repo.MarkActivityRead(ctx, tenant, []identity.RoomID{in, dm}, bob.User))
		same(t, "all of them", unread(), map[identity.RoomID]message.Unread{dm: {Room: dm, Messages: 1}})
		seq, err := repo.ReadUpTo(ctx, tenant, in, bob.User, called.ID)
		ok(t, err)
		same(t, "each one", seq, int64(20))
		late := reply(called, 21, ann, "one more")
		ok(t, repo.Add(ctx, late))
		same(t, "what comes next", unread()[in], message.Unread{Room: in, Threads: 1})
	})

	t.Run("activity", func(t *testing.T) {
		repo, addRoom := newRepo(t)
		in, dm := identity.NewRoomID(), identity.NewRoomID()
		for _, id := range []identity.RoomID{in, dm} {
			addRoom(tenant, id)
			s, err := repo.Lock(ctx, tenant, id)
			ok(t, err)
			s.Seq, s.Rev = 20, 20
			ok(t, repo.UpdateStream(ctx, s))
		}
		call := func(in identity.RoomID, seq int64, who, whom room.Participant, body string) message.Message {
			m := say(in, seq, who, body)
			m.Mentions = []message.Mention{{Participant: whom, Handle: "x"}, {Participant: whom, Handle: "x"}}
			return m
		}
		first := call(in, 2, ann, bob, "first")
		asked := call(in, 3, ann, bob, "asked")
		when := at.Add(10 * time.Minute)
		asked.Replies, asked.LastReplyAt = 2, &when
		within := call(in, 9, bot, bob, "within")
		within.Thread = asked.ID
		answer := say(in, 10, bob, "bob answers")
		answer.Thread = asked.ID
		gone := call(in, 7, ann, bob, "")
		gone.DeletedAt = &when
		for _, m := range []message.Message{
			call(in, 1, ann, bob, "before bob joined"), first, asked, call(in, 4, ann, ann, "of someone else"),
			call(in, 5, ann, room.Participant{User: bob.User, Workspace: identity.NewWorkspaceID()}, "of his agent"),
			call(in, 6, bob, bob, "himself"), gone, within, answer, call(in, 11, bot, bob, "last"), call(dm, 12, ann, bob, "in private"),
		} {
			ok(t, repo.Add(ctx, m))
		}
		rooms := []message.Membership{{Room: in, Since: at.Add(90 * time.Second)}, {Room: dm, Since: at, Direct: true}}
		list := func(kind message.ActivityKind, page query.Pagination) ([]string, bool) {
			t.Helper()
			got, more, err := repo.Activity(ctx, tenant, bob.User, rooms, kind, page)
			ok(t, err)
			out := []string{}
			for _, a := range got {
				line := string(a.Kind) + ": " + a.Message.Body
				if a.Unread {
					line += " (new)"
				}
				out = append(out, line)
			}
			return out, more
		}
		all := func() []string {
			got, _ := list("", query.Pagination{})
			return got
		}
		same(t, "all", all(), []string{"mention: last (new)", "thread: asked", "mention: asked (new)", "mention: first (new)"})
		got, more := list(message.ActivityMention, query.Pagination{})
		same(t, "mentions", got, []string{"mention: last (new)", "mention: within (new)", "mention: asked (new)", "mention: first (new)"})
		same(t, "no more", more, false)
		got, more = list("", query.Pagination{Limit: 2, Offset: 1})
		same(t, "a page", got, []string{"thread: asked", "mention: asked (new)"})
		same(t, "more", more, true)
		elsewhere, _, err := repo.Activity(ctx, other, bob.User, rooms, "", query.Pagination{})
		ok(t, err)
		same(t, "another tenant", len(elsewhere), 0)

		mentions := func() int {
			t.Helper()
			found, err := repo.Unread(ctx, tenant, bob.User, rooms)
			ok(t, err)
			n := 0
			for _, u := range found {
				n += u.Mentions
			}
			return n
		}
		same(t, "unread", mentions(), 3)
		ok(t, repo.MarkRead(ctx, tenant, in, bob.User, message.Read{Seq: 3}))
		same(t, "read with the room", all(), []string{"mention: last (new)", "thread: asked", "mention: asked", "mention: first"})
		same(t, "unread then", mentions(), 1)
		ok(t, repo.MarkRead(ctx, tenant, in, bob.User, message.Read{Seq: 9, Thread: asked.ID}))
		got, _ = list(message.ActivityMention, query.Pagination{})
		same(t, "read with its thread", got[:2], []string{"mention: last (new)", "mention: within"})
		ok(t, repo.MarkActivityRead(ctx, tenant, []identity.RoomID{in, dm}, bob.User))
		same(t, "read at once", all()[0], "mention: last")
		same(t, "nothing unread", mentions(), 0)
		found, err := repo.Unread(ctx, tenant, bob.User, rooms[:1])
		ok(t, err)
		same(t, "the rest of the room is still unread", found[0].Messages, 3)
	})
}
