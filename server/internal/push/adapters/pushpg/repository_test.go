package pushpg_test

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/database/dbtest"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/push"
	"github.com/ahoy-network/ahoy/server/internal/push/adapters/pushpg"
	"github.com/ahoy-network/ahoy/server/internal/push/pushtest"
	"github.com/ahoy-network/ahoy/server/internal/secretbox"
)

func box(t *testing.T, secret string) *secretbox.Box {
	t.Helper()
	b, err := secretbox.New(strings.Repeat(secret, 32))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestPostgresRepositoryContract(t *testing.T) {
	dbtest.URL(t) // skip cleanly when AHOY_TEST_DATABASE_URL is unset
	pushtest.RunRepositoryContract(t, func(t *testing.T) pushtest.Store { return pushpg.New(dbtest.Pool(t), box(t, "k")) })
}

func TestTheAddressIsSealed(t *testing.T) {
	pool := dbtest.Pool(t)
	d := push.Device{
		ID: identity.NewPushDeviceID(), Tenant: identity.NewTenantID(), User: identity.NewUserID(), Name: "iPhone",
		Address: pushtest.Address("secret"), CreatedAt: time.Now(), SeenAt: time.Now(),
	}
	if err := pushpg.New(pool, box(t, "k")).AddDevice(t.Context(), d); err != nil {
		t.Fatal(err)
	}
	var stored []byte
	if err := pool.QueryRow(t.Context(), `SELECT address FROM push_devices`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(stored, []byte("push.apple.com")) || bytes.Contains(stored, []byte(d.Auth)) {
		t.Fatal("the address is stored in the clear")
	}
}

func TestAnotherSecretStopsNobody(t *testing.T) {
	pool, ctx, now := dbtest.Pool(t), t.Context(), time.Now().UTC()
	before, after := pushpg.New(pool, box(t, "k")), pushpg.New(pool, box(t, "z"))
	user := identity.NewUserID()
	add := func(r *pushpg.Repository, name string) push.Device {
		d := push.Device{
			ID: identity.NewPushDeviceID(), Tenant: identity.NewTenantID(), User: user, Name: name,
			Address: pushtest.Address(name), CreatedAt: now, SeenAt: now,
		}
		if err := r.AddDevice(ctx, d); err != nil {
			t.Fatal(err)
		}
		if err := r.AddNotice(ctx, push.Notice{ID: identity.NewPushNoticeID(), Tenant: d.Tenant, Device: d.ID, User: user, Kind: push.KindDirect, Room: identity.NewRoomID(), Subject: "a", CreatedAt: now, DueAt: now}); err != nil {
			t.Fatal(err)
		}
		return d
	}
	old, fresh := add(before, "old"), add(after, "fresh")
	taken, err := after.Take(ctx, now.Add(time.Second), now.Add(time.Minute), 10)
	if err != nil || len(taken) != 2 {
		t.Fatalf("took %d, %v", len(taken), err)
	}
	for _, x := range taken {
		want := push.Address{}
		if x.Device.ID == fresh.ID {
			want = fresh.Address
		}
		if x.Device.Address != want {
			t.Fatalf("%s has %+v", x.Device.Name, x.Device.Address)
		}
	}
	if there, err := after.RenewDevice(ctx, old); err != nil || !there {
		t.Fatalf("renewed = %v, %v", there, err)
	}
	all, err := after.Devices(ctx, user, time.Time{})
	if err != nil || len(all) != 2 || all[0].Address == (push.Address{}) || all[1].Address == (push.Address{}) {
		t.Fatalf("devices %+v, %v", all, err)
	}
}
