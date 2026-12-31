// Package noticetest is the contract every notice.Repository must honour.
package noticetest

import (
	"context"
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/setting"
)

// Rooms are the ones the sources are for, and whose they are.
type Rooms map[identity.RoomID]identity.TenantID

// RunRepositoryContract exercises a notice.Repository that newRepo makes with
// those rooms.
func RunRepositoryContract(t *testing.T, newRepo func(t *testing.T, rooms Rooms) notice.Repository) {
	ctx, at := context.Background(), time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	tenant, other, in, second := identity.NewTenantID(), identity.NewTenantID(), identity.NewRoomID(), identity.NewRoomID()
	repo := newRepo(t, Rooms{in: tenant, second: tenant})
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	missing := func(err error) {
		t.Helper()
		var ex *errx.Error
		if !errx.As(err, &ex) || ex.Type != errx.TypeNotFound {
			t.Fatalf("got %v, want not found", err)
		}
	}
	add := func(name string, room identity.RoomID, minutes int) notice.Source {
		t.Helper()
		s := notice.Source{
			ID: identity.NewNoticeSourceID(), Tenant: tenant, Room: room, Kind: notice.KindApp, Name: name, Hint: "abcd", Hash: notice.HashOf(name),
			CreatedBy: identity.NewUserID(), CreatedAt: at.Add(time.Duration(minutes) * time.Minute),
		}
		ok(repo.Create(ctx, s))
		return s
	}
	sentry, grafana := add("Sentry", in, 0), add("Grafana", in, 1)
	elsewhere := add("Elsewhere", second, 2)

	got, err := repo.FindByHash(ctx, tenant, sentry.Hash)
	ok(err)
	if got.ID != sentry.ID || got.Name != "Sentry" || got.Room != in || got.CreatedBy != sentry.CreatedBy || !got.CreatedAt.Equal(at) || got.LastUsedAt != nil {
		t.Fatalf("got %+v", got)
	}
	_, err = repo.FindByHash(ctx, other, sentry.Hash)
	missing(err)
	rekeyed := sentry
	rekeyed.Name, rekeyed.Hash, rekeyed.Hint = "not stored", notice.HashOf("another"), "wxyz"
	ok(repo.SetKey(ctx, rekeyed))
	_, err = repo.FindByHash(ctx, tenant, sentry.Hash)
	missing(err)
	got, err = repo.FindByHash(ctx, tenant, rekeyed.Hash)
	ok(err)
	if got.ID != sentry.ID || got.Hint != "wxyz" || got.Name != "Sentry" {
		t.Errorf("with another key: %+v", got)
	}
	ok(repo.SetKey(ctx, sentry))
	for of, want := range map[identity.TenantID]int{tenant: 2, other: 0} {
		found, err := repo.FindMany(ctx, of, []identity.NoticeSourceID{sentry.ID, elsewhere.ID, identity.NewNoticeSourceID()})
		ok(err)
		if len(found) != want {
			t.Errorf("found %d, want %d", len(found), want)
		}
	}
	_, err = repo.FindByHash(ctx, tenant, notice.HashOf("nobody"))
	missing(err)
	_, err = repo.Lock(ctx, tenant, second, sentry.ID)
	missing(err)
	_, err = repo.Lock(ctx, other, in, sentry.ID)
	missing(err)
	_, err = repo.Lock(ctx, tenant, in, sentry.ID)
	ok(err)

	grafana.Recipe, grafana.Events, grafana.SignKey = notice.Written{Own: "version: 1"}, []string{"b", "a"}, "shared"
	ok(repo.Update(ctx, grafana))
	got, err = repo.Find(ctx, tenant, grafana.ID)
	ok(err)
	if got.Recipe != grafana.Recipe || !slices.Equal(got.Events, grafana.Events) || got.SignKey != "shared" {
		t.Errorf("the recipe: %+v", got)
	}

	for i, use := range []struct {
		after time.Duration
		want  int
	}{{0, 1}, {50 * time.Second, 2}, {55 * time.Second, 1}, {56 * time.Second, 2}, {time.Hour, 1}} {
		n, err := repo.Use(ctx, tenant, sentry.ID, at.Add(use.after))
		if err != nil || n != use.want {
			t.Fatalf("use %d: got %d %v, want %d", i, n, err, use.want)
		}
	}
	_, err = repo.Use(ctx, other, sentry.ID, at)
	missing(err)

	page, err := repo.List(ctx, tenant, in, query.Pagination{})
	ok(err)
	if page.Page.Total != 2 || len(page.Items) != 2 || page.Items[0].ID != grafana.ID || page.Items[1].LastUsedAt == nil {
		t.Fatalf("got %+v", page)
	}
	page, err = repo.List(ctx, tenant, in, query.Pagination{Limit: 1, Offset: 1})
	ok(err)
	if page.Page.Total != 2 || len(page.Items) != 1 || page.Items[0].ID != sentry.ID {
		t.Fatalf("second page: %+v", page)
	}
	page, err = repo.List(ctx, other, in, query.Pagination{})
	if err != nil || len(page.Items) != 0 {
		t.Fatalf("another tenant: %+v %v", page, err)
	}
	page, err = repo.ListAll(ctx, tenant, query.Pagination{Limit: 2})
	ok(err)
	if page.Page.Total != 3 || len(page.Items) != 2 || page.Items[0].ID != elsewhere.ID || page.Items[1].ID != grafana.ID {
		t.Fatalf("every room: %+v", page)
	}
	page, err = repo.ListAll(ctx, other, query.Pagination{})
	if err != nil || page.Page.Total != 0 || len(page.Items) != 0 {
		t.Fatalf("every room of another tenant: %+v %v", page, err)
	}

	pairing := func(id identity.NoticeSourceID) notice.Pairing {
		t.Helper()
		p, err := repo.Pairing(ctx, tenant, id)
		ok(err)
		return p
	}
	ok(repo.WantPairing(ctx, tenant, sentry.ID, at))
	ok(repo.SeePairing(ctx, tenant, sentry.ID, at))
	if p := pairing(sentry.ID); p != (notice.Pairing{}) {
		t.Fatalf("it never spoke of an account: %+v", p)
	}
	until := at.Add(time.Minute)
	ok(repo.SavePairing(ctx, tenant, sentry.ID, notice.Pairing{State: notice.PairingCode, Code: "2@abc", How: "scan it", CodeUntil: &until, SaidAt: at}))
	ok(repo.WantPairing(ctx, tenant, sentry.ID, until))
	ok(repo.WantPairing(ctx, other, sentry.ID, at))
	ok(repo.SeePairing(ctx, tenant, sentry.ID, at.Add(time.Second)))
	if p := pairing(sentry.ID); p.State != notice.PairingCode || p.Code != "2@abc" || p.How != "scan it" || p.CodeUntil == nil || !p.CodeUntil.Equal(until) ||
		p.WantedUntil == nil || !p.WantedUntil.Equal(until) || !p.SaidAt.Equal(at.Add(time.Second)) {
		t.Fatalf("got %+v", p)
	}
	ok(repo.SavePairing(ctx, other, sentry.ID, notice.Pairing{State: notice.PairingNeeded, SaidAt: at}))
	ok(repo.SavePairing(ctx, tenant, sentry.ID, notice.Pairing{State: notice.PairingDone, Account: "+51 9", SaidAt: at}))
	if p := pairing(sentry.ID); p.State != notice.PairingDone || p.Account != "+51 9" || p.Code != "" || p.CodeUntil != nil || p.WantedUntil == nil {
		t.Fatalf("got %+v", p)
	}
	if p, err := repo.Pairing(ctx, other, sentry.ID); err != nil || p.State != "" {
		t.Fatalf("another tenant: %+v %v", p, err)
	}

	settings := func(who identity.TenantID) notice.Configuration {
		t.Helper()
		c, err := repo.Configuration(ctx, who, sentry.ID)
		ok(err)
		return c
	}
	ok(repo.SeeConfiguration(ctx, tenant, sentry.ID, 0, at))
	if c := settings(tenant); c.Revision != 0 || c.SeenAt != nil {
		t.Fatalf("it never declared any: %+v", c)
	}
	least := 1.0
	declared := notice.Configuration{
		Specs:  []setting.Spec{{ID: "most", Name: "Most", Type: setting.Number, Min: &least, Default: "2"}, {ID: "key", Name: "Key", Type: setting.Secret}},
		Chosen: map[string]string{"most": "3", "key": "s3cret"}, Problems: map[string]string{"key": "it expired"}, Revision: 2, At: at,
	}
	ok(repo.SaveConfiguration(ctx, other, sentry.ID, declared))
	ok(repo.SaveConfiguration(ctx, tenant, sentry.ID, declared))
	ok(repo.SeeConfiguration(ctx, tenant, sentry.ID, 2, at))
	ok(repo.SeeConfiguration(ctx, tenant, sentry.ID, 1, at.Add(time.Second)))
	ok(repo.SeeConfiguration(ctx, other, sentry.ID, 2, at.Add(time.Hour)))
	c := settings(tenant)
	if !reflect.DeepEqual(c.Specs, declared.Specs) || !maps.Equal(c.Chosen, declared.Chosen) || !maps.Equal(c.Problems, declared.Problems) ||
		c.Revision != 2 || c.Taken != 2 || !c.At.Equal(at) || c.SeenAt == nil || !c.SeenAt.Equal(at.Add(time.Second)) {
		t.Fatalf("got %+v", c)
	}
	declared.Chosen, declared.Problems, declared.Revision = nil, nil, 3
	ok(repo.SaveConfiguration(ctx, tenant, sentry.ID, declared))
	if c := settings(tenant); len(c.Chosen) != 0 || len(c.Problems) != 0 || c.Revision != 3 || c.Taken != 2 || c.SeenAt == nil {
		t.Fatalf("got %+v", c)
	}
	if c := settings(other); c.Revision != 0 {
		t.Fatalf("another tenant: %+v", c)
	}

	thread := notice.Thread{Tenant: tenant, Source: sentry.ID, Room: in, Name: "pr-1", Opener: "a", CreatedAt: at}
	reserved := func(opener string) notice.Thread {
		t.Helper()
		x := thread
		x.Opener, x.CreatedAt = opener, at.Add(time.Hour)
		got, err := repo.Reserve(ctx, x)
		ok(err)
		return got
	}
	is := func(got notice.Thread, opener string, m identity.MessageID) {
		t.Helper()
		if got.Opener != opener || got.Message != m || got.Name != "pr-1" {
			t.Fatalf("got %+v, want it opened by %s with %v", got, opener, m)
		}
	}
	first, err := repo.Reserve(ctx, thread)
	ok(err)
	is(first, "a", identity.MessageID{})
	again := reserved("b")
	is(again, "a", identity.MessageID{})
	if !again.CreatedAt.Equal(at) {
		t.Fatalf("reserved at %v", again.CreatedAt)
	}
	stranger := thread
	stranger.Tenant = other
	_, err = repo.Reserve(ctx, stranger)
	missing(err)
	next := thread
	next.Opener = "b"
	ok(repo.Reopen(ctx, next, "z"))
	is(reserved("c"), "a", identity.MessageID{})
	ok(repo.Reopen(ctx, next, "a"))
	is(reserved("c"), "b", identity.MessageID{})
	thread.Message = identity.NewMessageID()
	ok(repo.Began(ctx, thread)) // of an opener that lost its turn
	is(reserved("c"), "b", identity.MessageID{})
	next.Message = identity.NewMessageID()
	ok(repo.Began(ctx, next))
	is(reserved("c"), "b", next.Message)
	thread.Opener = "d"
	ok(repo.Reopen(ctx, thread, "b")) // it began already
	is(reserved("c"), "b", next.Message)
	found, err := repo.FindThread(ctx, tenant, next.Message)
	ok(err)
	is(found, "b", next.Message)
	_, err = repo.FindThread(ctx, other, next.Message)
	missing(err)
	for i, use := range []struct {
		name  string
		after time.Duration
		want  int
	}{{"pr-1", 0, 1}, {"pr-1", time.Second, 2}, {"pr-1", time.Minute, 1}, {"never", 0, 0}} {
		if n, err := repo.UseThread(ctx, tenant, sentry.ID, use.name, at.Add(use.after)); err != nil || n != use.want {
			t.Fatalf("use of a thread %d: got %d %v, want %d", i, n, err, use.want)
		}
	}
	ok(repo.ForgetThread(ctx, other, next.Message))
	is(reserved("c"), "b", next.Message)
	ok(repo.ForgetThread(ctx, tenant, next.Message))
	is(reserved("c"), "c", identity.MessageID{})

	ok(repo.Seen(ctx, tenant, sentry.ID, at.Add(time.Hour)))
	charged := sentry
	charged.CreatedBy = identity.NewUserID()
	ok(repo.Update(ctx, charged))
	got, err = repo.FindByHash(ctx, tenant, sentry.Hash)
	ok(err)
	if got.CreatedBy != charged.CreatedBy || got.SeenAt == nil || !got.SeenAt.Equal(at.Add(time.Hour)) || got.Kind != notice.KindApp {
		t.Fatalf("got %+v", got)
	}

	reserved("e")
	ok(repo.Link(ctx, notice.Link{Tenant: tenant, Source: sentry.ID, Workspace: identity.NewWorkspaceID(), Owner: charged.CreatedBy, Grants: notice.Grants{}, CreatedAt: at}))
	moved := charged
	moved.Room, moved.CreatedBy = second, identity.NewUserID()
	stolen := moved
	stolen.Tenant = other
	ok(repo.Relocate(ctx, stolen))
	_, err = repo.Lock(ctx, tenant, in, sentry.ID)
	ok(err)
	ok(repo.Relocate(ctx, moved))
	got, err = repo.Lock(ctx, tenant, second, sentry.ID)
	ok(err)
	if got.CreatedBy != moved.CreatedBy || pairing(sentry.ID).Account != "+51 9" {
		t.Fatalf("got %+v", got)
	}
	if links, err := repo.Links(ctx, tenant, sentry.ID); err != nil || len(links) != 0 {
		t.Fatalf("it is not heard where it is now: %+v %v", links, err)
	}
	_, err = repo.Reserve(ctx, thread)
	missing(err) // it is no longer in that room
	thread.Room, thread.Opener, thread.Message = second, "f", identity.MessageID{}
	first, err = repo.Reserve(ctx, thread)
	ok(err)
	is(first, "f", identity.MessageID{})

	ok(repo.Delete(ctx, other, sentry.ID))
	_, err = repo.FindByHash(ctx, tenant, sentry.Hash)
	ok(err)
	ok(repo.Delete(ctx, tenant, sentry.ID))
	_, err = repo.FindByHash(ctx, tenant, sentry.Hash)
	missing(err)
}

// Conversation is a source and messages of its room, in order.
type Conversation struct {
	Tenant   identity.TenantID
	Source   identity.NoticeSourceID
	Messages []identity.MessageID
}

// RunOutboxContract exercises what a source has to send. newRepo makes a source
// whose room has that many messages.
func RunOutboxContract(t *testing.T, newRepo func(t *testing.T, messages int) (notice.Repository, Conversation)) {
	ctx, at := context.Background(), time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	repo, c := newRepo(t, 4)
	queue := func(i int, thread string) {
		t.Helper()
		if err := repo.Queue(ctx, notice.Outbound{Tenant: c.Tenant, Source: c.Source, Message: c.Messages[i], Thread: thread, Position: int64(i)}); err != nil {
			t.Fatal(err)
		}
	}
	take := func(after time.Duration, limit int, want ...int) {
		t.Helper()
		got, err := repo.Take(ctx, c.Tenant, c.Source, at.Add(after), at.Add(after+time.Minute), limit)
		if err != nil || len(got) != len(want) {
			t.Fatalf("got %+v %v, want %v", got, err, want)
		}
		for i, x := range got {
			if x.Message != c.Messages[want[i]] || x.Position != int64(want[i]) || x.Tenant != c.Tenant || x.Source != c.Source {
				t.Fatalf("got %+v, want %v", got, want)
			}
		}
	}
	settle := func(i int) {
		t.Helper()
		if err := repo.Settle(ctx, c.Tenant, c.Source, c.Messages[i]); err != nil {
			t.Fatal(err)
		}
	}
	queue(1, "ana") // out of order
	queue(0, "ana")
	queue(0, "ana") // twice
	queue(2, "luis")
	queue(3, "ana")
	if got, err := repo.Waiting(ctx, c.Tenant, c.Source); err != nil || len(got) != 4 || got[0].Thread != "ana" || got[2].Thread != "luis" {
		t.Fatalf("waiting: %+v %v", got, err)
	}
	if got, err := repo.Take(ctx, identity.NewTenantID(), c.Source, at, at.Add(time.Minute), 9); err != nil || len(got) != 0 {
		t.Fatalf("another tenant: %+v %v", got, err)
	}
	take(0, 1, 0)
	take(0, 9, 2)
	take(time.Second, 9) // both are taken, and what follows waits
	settle(0)
	take(2*time.Second, 9, 1)
	take(time.Hour, 9, 1, 2) // nobody said what became of them
	settle(1)
	settle(2)
	settle(2)
	take(time.Hour, 9, 3)
	settle(3)
	take(2*time.Hour, 9)
}

// RunToolsContract exercises what a repository keeps of the agents of a source
// and of what they ask. newRepo makes it with one source of the conversation.
func RunToolsContract(t *testing.T, newRepo func(t *testing.T, messages int) (notice.Repository, Conversation)) {
	ctx, at := context.Background(), time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	repo, c := newRepo(t, 1)
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	source, err := repo.Find(ctx, c.Tenant, c.Source)
	ok(err)
	source.Tools = notice.Tools{{Name: "pay", Description: "Pay", Input: json.RawMessage(`{"type":"object"}`), For: notice.ForTeam}}
	ok(repo.Update(ctx, source))
	if got, err := repo.Find(ctx, c.Tenant, c.Source); err != nil || !reflect.DeepEqual(got.Tools, source.Tools) {
		t.Fatalf("tools: %+v %v", got.Tools, err)
	}

	owner, agent := identity.NewUserID(), identity.NewWorkspaceID()
	link := notice.Link{Tenant: c.Tenant, Source: c.Source, Workspace: agent, Owner: owner, CreatedAt: at}
	ok(repo.Link(ctx, link))
	link.Grants = map[string]notice.Grant{"pay": notice.GrantAsk}
	ok(repo.Link(ctx, link))
	elsewhere := link
	elsewhere.Tenant = identity.NewTenantID()
	ok(repo.Link(ctx, elsewhere))
	links, err := repo.Links(ctx, c.Tenant, c.Source)
	ok(err)
	if len(links) != 1 || links[0].Owner != owner || links[0].Grants["pay"] != notice.GrantAsk || links[0].Workspace != agent {
		t.Fatalf("links: %+v", links)
	}
	linked, err := repo.LinkedTo(ctx, c.Tenant, agent)
	ok(err)
	if len(linked) != 1 || linked[0].Source.ID != c.Source || len(linked[0].Source.Tools) != 1 || linked[0].Link.Grants["pay"] != notice.GrantAsk {
		t.Fatalf("linked: %+v", linked)
	}
	gone := func(what string) {
		t.Helper()
		if got, err := repo.LinkedTo(ctx, c.Tenant, agent); err != nil || len(got) != 0 {
			t.Fatalf("%s: %+v %v", what, got, err)
		}
		ok(repo.Link(ctx, link))
	}
	ok(repo.UnlinkOwner(ctx, c.Tenant, identity.NewUserID(), agent))
	ok(repo.UnlinkRoom(ctx, c.Tenant, identity.NewRoomID(), agent))
	ok(repo.Unlink(ctx, identity.NewTenantID(), c.Source, agent))
	if got, err := repo.Links(ctx, c.Tenant, c.Source); err != nil || len(got) != 1 {
		t.Fatalf("still there: %+v %v", got, err)
	}
	ok(repo.UnlinkOwner(ctx, c.Tenant, owner, agent))
	gone("by its owner")
	ok(repo.UnlinkRoom(ctx, c.Tenant, source.Room, agent))
	gone("out of the room")
	ok(repo.Unlink(ctx, c.Tenant, c.Source, agent))
	gone("by itself")

	call := func(key string, state notice.CallState, minutes int) notice.Call {
		t.Helper()
		when := at.Add(time.Duration(minutes) * time.Minute)
		x := notice.Call{
			ID: identity.NewConnectorCallID(), Tenant: c.Tenant, Source: c.Source, Room: source.Room, Message: c.Messages[0], Thread: "519",
			Workspace: agent, Owner: owner, ClientKey: key, Tool: "pay", Arguments: json.RawMessage(`{"b":1, "a":2}`),
			Customer: notice.Customer{Via: c.Source, ID: "519", Name: "Ana"}, State: state, CreatedAt: when, UpdatedAt: when,
		}
		got, err := repo.Ask(ctx, x)
		ok(err)
		got.CreatedAt, got.UpdatedAt = got.CreatedAt.UTC(), got.UpdatedAt.UTC()
		if !reflect.DeepEqual(got, x) {
			t.Fatalf("got %+v, want %+v", got, x)
		}
		return x
	}
	old, fresh, asked := call("old", notice.CallQueued, 0), call("fresh", notice.CallQueued, 5), call("asked", notice.CallAsked, 6)
	newest := call("newest", notice.CallAsked, 7)
	again := fresh
	again.ID = identity.NewConnectorCallID()
	if got, err := repo.Ask(ctx, again); err != nil || got.ID != fresh.ID {
		t.Fatalf("the same key: %+v %v", got, err)
	}
	take := func(tenant identity.TenantID) []notice.Call {
		t.Helper()
		got, err := repo.TakeCalls(ctx, tenant, c.Source, at.Add(8*time.Minute), at, 9)
		ok(err)
		return got
	}
	if got := take(identity.NewTenantID()); len(got) != 0 {
		t.Fatalf("another tenant: %+v", got)
	}
	if got := take(c.Tenant); len(got) != 1 || got[0].ID != fresh.ID || got[0].State != notice.CallTaken {
		t.Fatalf("taken: %+v", got)
	}
	if got := take(c.Tenant); len(got) != 0 {
		t.Fatalf("taken twice: %+v", got)
	}
	if got, err := repo.CallsAsked(ctx, c.Tenant, owner, 9); err != nil || len(got) != 2 || got[0].ID != newest.ID || got[1].ID != asked.ID {
		t.Fatalf("asked: %+v %v", got, err)
	}
	fresh.State, fresh.Result, fresh.UpdatedAt = notice.CallDone, "paid", at.Add(9*time.Minute)
	for i, want := range []bool{true, false} {
		if moved, err := repo.Move(ctx, fresh, notice.CallTaken); err != nil || moved != want {
			t.Fatalf("move %d: %v %v", i, moved, err)
		}
	}
	if got, err := repo.FindCall(ctx, c.Tenant, fresh.ID); err != nil || got.State != notice.CallDone || got.Result != "paid" {
		t.Fatalf("got %+v %v", got, err)
	}
	if _, err := repo.FindCall(ctx, identity.NewTenantID(), old.ID); err == nil {
		t.Fatal("another tenant found it")
	}
	mine := room.Participant{User: owner, Workspace: agent}
	told := func(who room.Participant, want ...identity.ConnectorCallID) []notice.Call {
		t.Helper()
		got, err := repo.CallsToTell(ctx, c.Tenant, who, 9)
		ok(err)
		ids := []identity.ConnectorCallID{}
		for _, x := range got {
			ids = append(ids, x.ID)
		}
		if !slices.Equal(ids, want) {
			t.Fatalf("to tell: %+v", got)
		}
		return got
	}
	told(mine)
	newest.State, newest.Result, newest.Tell = notice.CallRefused, "not now", notice.TellWake
	if moved, err := repo.Move(ctx, newest, notice.CallAsked); err != nil || !moved {
		t.Fatalf("refused: %v %v", moved, err)
	}
	ok(repo.ExpireCalls(ctx, c.Tenant, asked.CreatedAt.Add(-time.Second), at))
	told(mine, newest.ID)
	ok(repo.ExpireCalls(ctx, c.Tenant, asked.CreatedAt, at.Add(time.Hour)))
	if got := told(mine, newest.ID, asked.ID); got[0].Tell != notice.TellWake || got[0].Result != "not now" || got[1].Tell != notice.TellRead || got[1].State != notice.CallExpired {
		t.Fatalf("to tell: %+v", got)
	}
	told(room.Participant{User: identity.NewUserID(), Workspace: agent})
	all := []identity.ConnectorCallID{newest.ID, asked.ID, fresh.ID}
	ok(repo.TellCalls(ctx, c.Tenant, mine, all, notice.TellRead))
	if got := told(mine, newest.ID, asked.ID); got[0].Tell != notice.TellRead {
		t.Fatalf("heard of: %+v", got)
	}
	ok(repo.TellCalls(ctx, c.Tenant, mine, all, notice.TellNothing))
	told(mine)
	ok(repo.Delete(ctx, c.Tenant, c.Source))
	if _, err := repo.FindCall(ctx, c.Tenant, old.ID); err == nil {
		t.Fatal("it outlived its source")
	}
}
