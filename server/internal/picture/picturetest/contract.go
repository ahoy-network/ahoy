// Package picturetest holds the Repository contract suite run against every
// adapter (in-memory and Postgres), so they cannot drift apart.
package picturetest

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/picture"
)

// RunRepositoryContract exercises a picture.Repository.
func RunRepositoryContract(t *testing.T, newRepo func(t *testing.T) picture.Repository) {
	ctx := context.Background()
	at := time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)
	tenant, other := identity.NewTenantID(), identity.NewTenantID()
	ann, laptop := picture.OfPerson(identity.NewUserID()), picture.OfAgent(identity.NewWorkspaceID())
	of := func(tenant identity.TenantID, s picture.Subject, version string) picture.Picture {
		return picture.Picture{
			Tenant: tenant, Info: picture.Info{Subject: s, Version: version},
			ContentType: "image/png", Data: []byte("data of " + version), UpdatedAt: at,
		}
	}
	save := func(t *testing.T, repo picture.Repository, p picture.Picture) {
		t.Helper()
		if err := repo.Save(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	missing := func(t *testing.T, repo picture.Repository, tenant identity.TenantID, s picture.Subject) {
		t.Helper()
		_, err := repo.Find(ctx, tenant, s)
		var ex *errx.Error
		if !errors.As(err, &ex) || ex.Type != errx.TypeNotFound {
			t.Fatalf("want NotFound, got %v", err)
		}
	}

	t.Run("a subject has one picture, in its tenant", func(t *testing.T) {
		repo := newRepo(t)
		save(t, repo, of(tenant, ann, "one"))
		next := of(tenant, ann, "two")
		next.ContentType, next.UpdatedAt = "image/jpeg", at.Add(time.Hour)
		save(t, repo, next)
		got, err := repo.Find(ctx, tenant, ann)
		if err != nil || got.Info != next.Info || got.Tenant != tenant || got.ContentType != "image/jpeg" ||
			!bytes.Equal(got.Data, next.Data) || !got.UpdatedAt.Equal(next.UpdatedAt) {
			t.Fatalf("the last one: %+v %v", got, err)
		}
		missing(t, repo, other, ann)
		missing(t, repo, tenant, laptop)
	})

	t.Run("list", func(t *testing.T) {
		repo := newRepo(t)
		if got, err := repo.List(ctx, tenant); err != nil || got == nil || len(got) != 0 {
			t.Fatalf("none is []: %v %v", got, err)
		}
		for _, s := range []picture.Subject{picture.OfTeam(), ann, laptop} {
			save(t, repo, of(tenant, s, string(s.Kind)))
		}
		save(t, repo, of(other, picture.OfTeam(), "foreign"))
		got, err := repo.List(ctx, tenant)
		if err != nil || len(got) != 3 || got[0] != (picture.Info{Subject: laptop, Version: "agent"}) ||
			got[1] != (picture.Info{Subject: ann, Version: "person"}) || got[2] != (picture.Info{Subject: picture.OfTeam(), Version: "team"}) {
			t.Fatalf("list: %+v %v", got, err)
		}
	})

	t.Run("a mascot takes the place of the picture, and is told whole", func(t *testing.T) {
		repo := newRepo(t)
		save(t, repo, of(tenant, laptop, "one"))
		mascot := picture.Mascot{Character: "octopus", Color: "lilac", Eyes: "round", Extra: "sailor"}.For(tenant, laptop.Workspace, at)
		save(t, repo, mascot)
		if got, err := repo.List(ctx, tenant); err != nil || len(got) != 1 || got[0] != mascot.Info || got[0].Mascot.Extra != "sailor" {
			t.Fatalf("list: %+v %v", got, err)
		}
		if got, err := repo.Find(ctx, tenant, laptop); err != nil || got.Info != mascot.Info || got.ContentType != picture.MascotType {
			t.Fatalf("find: %+v %v", got, err)
		}
		save(t, repo, of(tenant, laptop, "two"))
		if got, err := repo.List(ctx, tenant); err != nil || len(got) != 1 || got[0].Mascot != (picture.Mascot{}) {
			t.Fatalf("a picture again: %+v %v", got, err)
		}
	})

	t.Run("delete", func(t *testing.T) {
		repo := newRepo(t)
		save(t, repo, of(tenant, ann, "one"))
		save(t, repo, of(other, ann, "one"))
		for _, want := range []bool{true, false} {
			if had, err := repo.Delete(ctx, tenant, ann); err != nil || had != want {
				t.Fatalf("deleted=%v %v, want %v", had, err, want)
			}
		}
		missing(t, repo, tenant, ann)
		if _, err := repo.Find(ctx, other, ann); err != nil {
			t.Fatalf("another tenant keeps its own: %v", err)
		}
	})
}
