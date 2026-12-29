// Package pushtest has the contract of push.Repository and push.Finder.
package pushtest

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/push"
)

// Store is what an adapter implements.
type Store interface {
	push.Repository
	push.Finder
}

// Address returns a valid address that ends in name. Its keys are those of the
// example of RFC 8291.
func Address(name string) push.Address {
	return push.Address{
		Endpoint: "https://web.push.apple.com/" + name,
		P256dh:   "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4",
		Auth:     "BTBZMqHH6r4Tts7J_aSIgg",
	}
}

// RunRepositoryContract exercises a Store. newStore must return an empty one
// each call.
func RunRepositoryContract(t *testing.T, newStore func(t *testing.T) Store) {
	ctx := context.Background()
	t0 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	tenant, other := identity.NewTenantID(), identity.NewTenantID()
	ann, bob := identity.NewUserID(), identity.NewUserID()
	ok := func(t *testing.T, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	device := func(user identity.UserID, name string, seen time.Time) push.Device {
		return push.Device{
			ID: identity.NewPushDeviceID(), Tenant: tenant, User: user, Session: identity.NewSessionID(), Name: name,
			Address: Address(name), CreatedAt: t0, SeenAt: seen,
		}
	}
	has := func(t *testing.T, s Store, user identity.UserID, since time.Time, want ...push.Device) {
		t.Helper()
		got, err := s.Devices(ctx, user, since)
		ok(t, err)
		if len(got) != len(want) {
			t.Fatalf("%d devices, want %d", len(got), len(want))
		}
		for i := range got {
			got[i].CreatedAt, got[i].SeenAt = got[i].CreatedAt.UTC(), got[i].SeenAt.UTC()
			if !reflect.DeepEqual(got[i], want[i]) {
				t.Fatalf("device %d is\n%+v, want\n%+v", i, got[i], want[i])
			}
		}
	}
	notice := func(d push.Device, subject string, due time.Time) push.Notice {
		return push.Notice{
			ID: identity.NewPushNoticeID(), Tenant: tenant, Device: d.ID, User: d.User, Kind: push.KindDirect, Room: identity.NewRoomID(),
			Subject: subject, CreatedAt: t0, DueAt: due,
		}
	}
	take := func(t *testing.T, s Store, now time.Time, limit int, want ...push.Notice) {
		t.Helper()
		got, err := s.Take(ctx, now, now.Add(time.Minute), limit)
		ok(t, err)
		if len(got) != len(want) {
			t.Fatalf("took %d, want %d", len(got), len(want))
		}
		for i, x := range got {
			w := want[i]
			w.DueAt, w.Attempts = now.Add(time.Minute), x.Notice.Attempts
			x.Notice.CreatedAt, x.Notice.DueAt = x.Notice.CreatedAt.UTC(), x.Notice.DueAt.UTC()
			if x.Notice != w || x.Notice.Attempts == 0 || x.Device.ID != w.Device || x.Device.Address == (push.Address{}) {
				t.Fatalf("took\n%+v, want\n%+v", x, w)
			}
		}
	}

	t.Run("devices", func(t *testing.T) {
		s := newStore(t)
		phone, desk, bobs := device(ann, "phone", t0), device(ann, "desk", t0.Add(time.Hour)), device(bob, "bobs", t0)
		for _, d := range []push.Device{phone, desk, bobs} {
			ok(t, s.AddDevice(ctx, d))
		}
		has(t, s, ann, time.Time{}, desk, phone)
		has(t, s, ann, t0, desk)

		phone.Name, phone.SeenAt, phone.Session, phone.Address = "renamed", t0.Add(2*time.Hour), identity.SessionID{}, Address("moved")
		renews := func(d push.Device, want bool) {
			t.Helper()
			there, err := s.RenewDevice(ctx, d)
			ok(t, err)
			if there != want {
				t.Fatalf("renewed = %v, want %v", there, want)
			}
		}
		renews(phone, true)
		notHers := phone
		notHers.User = bob
		renews(notHers, false)
		renews(device(ann, "never", t0), false)
		has(t, s, ann, time.Time{}, phone, desk)

		// The browser of ann is of bob from now on.
		taken := device(bob, "moved", t0.Add(time.Hour))
		ok(t, s.AddNotice(ctx, notice(phone, "a", t0)))
		ok(t, s.AddDevice(ctx, taken))
		has(t, s, ann, time.Time{}, desk)
		has(t, s, bob, time.Time{}, taken, bobs)
		take(t, s, t0, 10)

		stolen := desk
		stolen.User = bob
		for _, c := range []struct {
			d    push.Device
			want bool
		}{{stolen, false}, {desk, true}, {desk, false}} {
			there, err := s.DeleteDevice(ctx, c.d)
			ok(t, err)
			if there != c.want {
				t.Fatalf("deleted = %v, want %v", there, c.want)
			}
		}
		has(t, s, ann, time.Time{})
		ok(t, s.DeleteIdle(ctx, t0.Add(time.Minute)))
		has(t, s, bob, time.Time{}, taken)
	})

	t.Run("preferences", func(t *testing.T) {
		s := newStore(t)
		check := func(in identity.TenantID, user identity.UserID, want push.Preferences) {
			t.Helper()
			got, err := s.Preferences(ctx, in, user)
			ok(t, err)
			if got != want {
				t.Fatalf("%+v, want %+v", got, want)
			}
		}
		check(tenant, ann, push.Everything())
		for _, p := range []push.Preferences{{Direct: true}, {Mentions: true}, {Waiting: true}, {}} {
			ok(t, s.SetPreferences(ctx, tenant, ann, p))
			check(tenant, ann, p)
		}
		check(other, ann, push.Everything())
		check(tenant, bob, push.Everything())
	})

	t.Run("notices", func(t *testing.T) {
		s := newStore(t)
		phone, desk := device(ann, "phone", t0), device(ann, "desk", t0)
		ok(t, s.AddDevice(ctx, phone))
		ok(t, s.AddDevice(ctx, desk))
		first, second, third := notice(phone, "a", t0), notice(desk, "a", t0.Add(time.Second)), notice(phone, "b", t0.Add(time.Hour))
		for _, n := range []push.Notice{second, first, third, notice(phone, "a", t0), notice(device(ann, "gone", t0), "a", t0)} {
			ok(t, s.AddNotice(ctx, n))
		}
		take(t, s, t0.Add(-time.Second), 10)
		take(t, s, t0.Add(time.Second), 1, first)
		take(t, s, t0.Add(2*time.Second), 10, second)
		take(t, s, t0.Add(2*time.Second), 10) // both are taken
		take(t, s, t0.Add(2*time.Minute), 10, first, second)

		foreign := first
		foreign.Tenant, foreign.DueAt = other, t0
		ok(t, s.Postpone(ctx, foreign))
		ok(t, s.DeleteNotice(ctx, foreign))
		later := first
		later.DueAt = t0.Add(30 * time.Minute)
		ok(t, s.Postpone(ctx, later))
		ok(t, s.DeleteNotice(ctx, second))
		take(t, s, t0.Add(29*time.Minute), 10)
		take(t, s, t0.Add(30*time.Minute), 10, first)
		_, err := s.DeleteDevice(ctx, phone)
		ok(t, err)
		take(t, s, t0.Add(2*time.Hour), 10)
	})
}
