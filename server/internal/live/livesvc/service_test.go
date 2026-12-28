package livesvc_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"slices"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/live"
	"github.com/ahoy-network/ahoy/server/internal/live/livesvc"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// inside answers PeopleIn; nothing else is asked.
type inside struct {
	room.Queries
	people []identity.UserID
	err    error
}

func (q *inside) PeopleIn(_ context.Context, _ identity.TenantID, _ identity.RoomID, among []identity.UserID) ([]identity.UserID, error) {
	var out []identity.UserID
	for _, u := range among {
		if slices.Contains(q.people, u) {
			out = append(out, u)
		}
	}
	return out, q.err
}

// loop delivers a notice right where it was announced.
type loop struct{ to live.Receiver }

func (l *loop) Announce(ctx context.Context, n live.Notice) error { l.to.Deliver(ctx, n); return nil }

func ready(s live.Subscription) bool {
	select {
	case <-s.Ready():
		return true
	default:
		return false
	}
}

func TestWhoHearsWhat(t *testing.T) {
	tenant, in, gone := identity.NewTenantID(), identity.NewRoomID(), identity.NewRoomID()
	ann, bob, eve := identity.NewUserID(), identity.NewUserID(), identity.NewUserID()
	said := live.Signals{Messages: map[identity.RoomID]int64{in: 7}}
	rooms, sync, none := live.Signals{Rooms: true}, live.Signals{Sync: true}, live.Signals{}
	for name, tc := range map[string]struct {
		n                    live.Notice
		err                  error
		ann, bob, eve, other live.Signals
	}{
		"a message reaches who is in": {n: live.Notice{Topic: live.TopicMessages, Room: in, Rev: 7}, ann: said, bob: said},
		"a room, and who left it":     {n: live.Notice{Topic: live.TopicRooms, Room: in, Users: []identity.UserID{eve}}, ann: rooms, bob: rooms, eve: rooms},
		"only some people":            {n: live.Notice{Topic: live.TopicRooms, Users: []identity.UserID{bob}}, bob: rooms},
		"the inbox of someone":        {n: live.Notice{Topic: live.TopicInbox, Users: []identity.UserID{bob}}, bob: live.Signals{Inbox: true}},
		"the agents of someone":       {n: live.Notice{Topic: live.TopicAgents, Users: []identity.UserID{bob}}, bob: live.Signals{Agents: true}},
		"who is in the team":          {n: live.Notice{Topic: live.TopicTeam}, ann: live.Signals{Team: true}, bob: live.Signals{Team: true}, eve: live.Signals{Team: true}},
		"the profile of someone":      {n: live.Notice{Topic: live.TopicPeople}, ann: live.Signals{People: true}, bob: live.Signals{People: true}, eve: live.Signals{People: true}},
		"what an agent is doing":      {n: live.Notice{Topic: live.TopicActivity}, ann: live.Signals{Activity: true}, bob: live.Signals{Activity: true}, eve: live.Signals{Activity: true}},
		"the context of a room":       {n: live.Notice{Topic: live.TopicContext, Room: in}, ann: live.Signals{Context: true}, bob: live.Signals{Context: true}},
		"the context of an agent":     {n: live.Notice{Topic: live.TopicContext, Users: []identity.UserID{eve}}, eve: live.Signals{Context: true}},
		"the whole tenant":            {n: live.Notice{Topic: live.TopicRooms}, ann: rooms, bob: rooms, eve: rooms},
		"a topic from the future":     {n: live.Notice{Topic: "tasks", Room: in}, ann: sync, bob: sync},
		"not knowing who is in":       {n: live.Notice{Topic: live.TopicMessages, Room: gone, Rev: 1}, err: errors.New("db"), ann: sync, bob: sync, eve: sync},
	} {
		t.Run(name, func(t *testing.T) {
			to := &loop{}
			svc := livesvc.New(to, &inside{people: []identity.UserID{ann, bob}, err: tc.err}, slog.New(slog.NewTextHandler(io.Discard, nil)))
			to.to = svc
			subs := map[string]live.Subscription{
				"ann": svc.Subscribe(tenant, ann), "ann's phone": svc.Subscribe(tenant, ann), "bob": svc.Subscribe(tenant, bob),
				"eve": svc.Subscribe(tenant, eve), "other tenant": svc.Subscribe(identity.NewTenantID(), ann),
			}
			for who, s := range subs {
				if !ready(s) || !reflect.DeepEqual(s.Take(), sync) {
					t.Fatalf("%s must start with sync", who)
				}
			}
			tc.n.Tenant = tenant
			if err := svc.Announce(t.Context(), tc.n); err != nil {
				t.Fatal(err)
			}
			want := map[string]live.Signals{"ann": tc.ann, "ann's phone": tc.ann, "bob": tc.bob, "eve": tc.eve, "other tenant": tc.other}
			for who, s := range subs {
				heard := ready(s)
				if got := s.Take(); !reflect.DeepEqual(got, want[who]) || heard != !reflect.DeepEqual(got, none) {
					t.Errorf("%s: got %+v (ready %v), want %+v", who, got, heard, want[who])
				}
			}
		})
	}
}

func TestSlowConnectionsMergeNotices(t *testing.T) {
	tenant, ann := identity.NewTenantID(), identity.NewUserID()
	a, b := identity.NewRoomID(), identity.NewRoomID()
	svc := livesvc.New(nil, &inside{people: []identity.UserID{ann}}, slog.Default())
	sub := svc.Subscribe(tenant, ann)
	sub.Take()
	for rev := int64(1); rev <= 500; rev++ {
		svc.Deliver(t.Context(), live.Notice{Tenant: tenant, Topic: live.TopicMessages, Room: a, Rev: rev})
	}
	svc.Deliver(t.Context(), live.Notice{Tenant: tenant, Topic: live.TopicMessages, Room: a, Rev: 3}) // late
	svc.Deliver(t.Context(), live.Notice{Tenant: tenant, Topic: live.TopicMessages, Room: b, Rev: 2})
	if got := sub.Take().Messages; !reflect.DeepEqual(got, map[identity.RoomID]int64{a: 500, b: 2}) {
		t.Fatalf("merged: %v", got)
	}

	svc.Resync()
	if !sub.Take().Sync {
		t.Fatal("resync must reach every connection")
	}
	sub.Close()
	sub.Close() // closing twice is fine
	svc.Resync()
	if sub.Take().Sync {
		t.Fatal("a closed connection hears nothing")
	}
}

func TestStopEndsEveryConnection(t *testing.T) {
	svc := livesvc.New(nil, &inside{}, slog.Default())
	before := svc.Subscribe(identity.NewTenantID(), identity.NewUserID())
	svc.Stop()
	svc.Stop()
	after := svc.Subscribe(identity.NewTenantID(), identity.NewUserID())
	for _, s := range []live.Subscription{before, after} {
		select {
		case <-s.Done():
		default:
			t.Fatal("still open")
		}
	}
}
