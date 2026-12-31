// Package filetest holds the contract suites run against every adapter of
// file.Repository and file.Storage, so they cannot drift apart.
package filetest

import (
	"errors"
	"io"
	"reflect"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/identity"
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

// RunRepositoryContract exercises a file.Repository. newRepo returns an empty
// one.
func RunRepositoryContract(t *testing.T, newRepo func(t *testing.T) file.Repository) {
	ctx, at := t.Context(), time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)
	tenant, other, ann := identity.NewTenantID(), identity.NewTenantID(), identity.NewUserID()

	t.Run("policy", func(t *testing.T) {
		repo := newRepo(t)
		p, err := repo.Policy(ctx, tenant)
		ok(t, err)
		same(t, "never changed", p, file.DefaultPolicy())
		for _, want := range []file.Policy{
			{People: false, Agents: file.AgentsNone, MaxBytes: 5, SpaceBytes: 6},
			{People: true, Agents: file.AgentsFree, MaxBytes: 7, SpaceBytes: 8},
		} {
			ok(t, repo.SavePolicy(ctx, tenant, want, ann, at))
			p, err = repo.LockPolicy(ctx, tenant)
			ok(t, err)
			same(t, "changed", p, want)
		}
		p, err = repo.Policy(ctx, other)
		ok(t, err)
		same(t, "of another tenant", p, file.DefaultPolicy())
	})

	t.Run("files", func(t *testing.T) {
		repo := newRepo(t)
		soon, room := at.Add(time.Hour), identity.NewRoomID()
		f := file.File{Info: file.Info{ID: identity.NewFileID(), Name: "a.pdf", Size: 10}, Tenant: tenant, Owner: ann, CreatedAt: at, ExpiresAt: &soon}
		g := file.File{Info: file.Info{ID: identity.NewFileID(), Name: "b.png", Size: 5}, Tenant: tenant, Owner: ann, Workspace: identity.NewWorkspaceID(), CreatedAt: at}
		ok(t, repo.Create(ctx, f))
		ok(t, repo.Create(ctx, g))
		check := func(want file.File) {
			t.Helper()
			for _, find := range []func() (file.File, error){
				func() (file.File, error) { return repo.Find(ctx, tenant, want.ID) },
				func() (file.File, error) { return repo.Lock(ctx, tenant, want.ID) },
			} {
				got, err := find()
				ok(t, err)
				got.CreatedAt = got.CreatedAt.UTC()
				if got.ExpiresAt != nil {
					utc := got.ExpiresAt.UTC()
					got.ExpiresAt = &utc
				}
				same(t, "stored", got, want)
			}
		}
		check(f)
		check(g)
		used, err := repo.Used(ctx, tenant)
		ok(t, err)
		same(t, "used", used, int64(15))
		used, err = repo.Used(ctx, other)
		ok(t, err)
		same(t, "used by another", used, int64(0))

		for now, want := range map[time.Time][]identity.FileID{at: {}, soon: {f.ID}} {
			got, err := repo.Expired(ctx, tenant, now, 10)
			ok(t, err)
			same(t, "expired", append([]identity.FileID{}, got...), want)
		}
		g.Received, g.Type, g.Width, g.Height, g.Room, g.Draft, g.Message, g.ExpiresAt = 5, "image/png", 3, 4, room, identity.NewDraftID(), identity.NewMessageID(), &soon
		ok(t, repo.Update(ctx, g))
		check(g)
		got, err := repo.InRoom(ctx, tenant, room, 10)
		ok(t, err)
		same(t, "in the room", got, []identity.FileID{g.ID})

		_, err = repo.Find(ctx, other, f.ID)
		notFound(t, err)
		notFound(t, repo.Delete(ctx, other, f.ID))
		stolen := f
		stolen.Tenant = other
		notFound(t, repo.Update(ctx, stolen))
		ok(t, repo.Delete(ctx, tenant, f.ID))
		_, err = repo.Find(ctx, tenant, f.ID)
		notFound(t, err)
	})
}

// RunStorageContract exercises a file.Storage.
func RunStorageContract(t *testing.T, s file.Storage) {
	ctx, tenant, id := t.Context(), identity.NewTenantID(), identity.NewFileID()
	_, err := s.Open(ctx, tenant, id)
	notFound(t, err)
	ok(t, s.Write(ctx, tenant, id, 0, []byte("hello ")))
	ok(t, s.Write(ctx, tenant, id, 6, []byte("wor")))
	ok(t, s.Write(ctx, tenant, id, 6, []byte("world")))
	in, err := s.Open(ctx, tenant, id)
	ok(t, err)
	raw, err := io.ReadAll(in)
	ok(t, err)
	same(t, "content", string(raw), "hello world")
	_, err = in.Seek(6, io.SeekStart)
	ok(t, err)
	raw, err = io.ReadAll(in)
	ok(t, err)
	same(t, "from an offset", string(raw), "world")
	ok(t, in.Close())
	_, err = s.Open(ctx, identity.NewTenantID(), id)
	notFound(t, err)
	_, err = s.OpenThumbnail(ctx, tenant, id)
	notFound(t, err)
	ok(t, s.WriteThumbnail(ctx, tenant, id, []byte("a longer one")))
	ok(t, s.WriteThumbnail(ctx, tenant, id, []byte("small")))
	in, err = s.OpenThumbnail(ctx, tenant, id)
	ok(t, err)
	raw, err = io.ReadAll(in)
	ok(t, err)
	same(t, "thumbnail", string(raw), "small")
	ok(t, in.Close())
	_, err = s.OpenThumbnail(ctx, identity.NewTenantID(), id)
	notFound(t, err)
	ok(t, s.Delete(ctx, tenant, id))
	ok(t, s.Delete(ctx, tenant, id))
	_, err = s.Open(ctx, tenant, id)
	notFound(t, err)
	_, err = s.OpenThumbnail(ctx, tenant, id)
	notFound(t, err)

	other := identity.NewTenantID()
	for _, x := range []identity.TenantID{tenant, other} {
		ok(t, s.Write(ctx, x, id, 0, []byte("hello")))
	}
	ok(t, s.DeleteAll(ctx, tenant))
	ok(t, s.DeleteAll(ctx, tenant))
	_, err = s.Open(ctx, tenant, id)
	notFound(t, err)
	in, err = s.Open(ctx, other, id)
	ok(t, err)
	ok(t, in.Close())
}
