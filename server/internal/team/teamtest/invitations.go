package teamtest

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/team"
)

func byEmail(tm team.Team, email string, at time.Time) team.Invitation {
	return team.Invitation{
		ID: identity.NewInvitationID(), Tenant: tm.Tenant, Kind: team.InvitationEmail, State: team.InvitationOpen, Email: email,
		TokenHash: team.HashInvitationToken(email), ProviderID: "i-1", Role: permission.RoleAdmin, Rooms: []identity.RoomID{identity.NewRoomID(), identity.NewRoomID()},
		Note: "for sales", MaxUses: 1, InvitedBy: identity.NewUserID(), CreatedAt: at, ExpiresAt: at.Add(time.Hour),
	}
}

func byLink(tm team.Team, token string, at time.Time) team.Invitation {
	return team.Invitation{
		ID: identity.NewInvitationID(), Tenant: tm.Tenant, Kind: team.InvitationLink, State: team.InvitationOpen,
		TokenHash: team.HashInvitationToken(token), Role: permission.RoleMember, Rooms: []identity.RoomID{}, MaxUses: 25,
		InvitedBy: identity.NewUserID(), CreatedAt: at, ExpiresAt: at.Add(time.Hour),
	}
}

func sameInvitation(a, b team.Invitation) bool {
	return a.ID == b.ID && a.Tenant == b.Tenant && a.Kind == b.Kind && a.State == b.State && slices.Equal(a.TokenHash, b.TokenHash) &&
		a.Email == b.Email && a.ProviderID == b.ProviderID && a.Role == b.Role && slices.Equal(a.Rooms, b.Rooms) && a.Note == b.Note &&
		a.MaxUses == b.MaxUses && a.Uses == b.Uses && a.InvitedBy == b.InvitedBy && a.DecidedBy == b.DecidedBy &&
		a.CreatedAt.Equal(b.CreatedAt) && a.ExpiresAt.Equal(b.ExpiresAt)
}

func runInvitations(t *testing.T, build func(*testing.T) team.Store, create func(*testing.T, team.Store, string) team.Team) {
	ctx := context.Background()
	add := func(t *testing.T, r team.Store, all ...team.Invitation) {
		t.Helper()
		for _, i := range all {
			if err := r.AddInvitation(ctx, i); err != nil {
				t.Fatal(err)
			}
		}
	}

	t.Run("a team starts asking for approval", func(t *testing.T) {
		r := build(t)
		tm, other := create(t, r, "acme"), create(t, r, "other")
		want := team.Door{Policy: team.InviteApproval}
		if got, err := r.Door(ctx, tm.Tenant); err != nil || got != want {
			t.Fatalf("%+v %v", got, err)
		}
		changed := team.Door{Policy: team.InviteEveryone, Paused: true}
		if err := r.SetDoor(ctx, tm.Tenant, changed); err != nil {
			t.Fatal(err)
		}
		if got, err := r.Door(ctx, tm.Tenant); err != nil || got != changed {
			t.Fatalf("%+v %v", got, err)
		}
		if got, err := r.Door(ctx, other.Tenant); err != nil || got != want {
			t.Fatalf("another team changed: %+v %v", got, err)
		}
		_, err := r.Door(ctx, identity.NewTenantID())
		wantType(t, err, errx.TypeNotFound)
	})

	t.Run("invitations round trip", func(t *testing.T) {
		r := build(t)
		tm, other := create(t, r, "acme"), create(t, r, "other")
		email, link := byEmail(tm, "bob@acme.test", start), byLink(tm, "link", start)
		proposal := byEmail(tm, "cat@acme.test", start)
		proposal.State, proposal.ProviderID, proposal.TokenHash, proposal.ExpiresAt = team.InvitationProposed, "", nil, time.Time{}
		add(t, r, email, link, proposal)
		for _, want := range []team.Invitation{email, link, proposal} {
			if got, err := r.Invitation(ctx, tm.Tenant, want.ID); err != nil || !sameInvitation(got, want) {
				t.Fatalf("got %+v %v\nwant %+v", got, err, want)
			}
		}
		_, err := r.Invitation(ctx, other.Tenant, email.ID)
		wantType(t, err, errx.TypeNotFound)

		proposal.State, proposal.ProviderID, proposal.TokenHash = team.InvitationOpen, "i-2", team.HashInvitationToken("again")
		proposal.Uses, proposal.DecidedBy, proposal.ExpiresAt = 1, identity.NewUserID(), start.Add(2*time.Hour)
		if err := r.UpdateInvitation(ctx, proposal); err != nil {
			t.Fatal(err)
		}
		if got, err := r.Invitation(ctx, tm.Tenant, proposal.ID); err != nil || !sameInvitation(got, proposal) {
			t.Fatalf("got %+v %v\nwant %+v", got, err, proposal)
		}
		wantType(t, r.UpdateInvitation(ctx, byLink(tm, "unknown", start)), errx.TypeNotFound)
	})

	t.Run("lists what waits and what was declined, newest first", func(t *testing.T) {
		r := build(t)
		tm, other := create(t, r, "acme"), create(t, r, "other")
		var want []identity.InvitationID
		for n, state := range []team.InvitationState{team.InvitationOpen, team.InvitationProposed, team.InvitationDeclined, team.InvitationRevoked} {
			i := byEmail(tm, "n@acme.test", start.Add(time.Duration(n)*time.Minute))
			i.State, i.TokenHash = state, nil
			if state == team.InvitationDeclined {
				i.DecidedBy = identity.NewUserID()
			}
			add(t, r, i)
			if state != team.InvitationRevoked {
				want = append([]identity.InvitationID{i.ID}, want...)
			}
		}
		refused := byEmail(tm, "no@acme.test", start) // by whom it was for
		refused.State = team.InvitationDeclined
		add(t, r, refused, byLink(other, "other", start))
		got, err := r.Invitations(ctx, tm.Tenant)
		if err != nil || len(got) != len(want) {
			t.Fatalf("%d %v", len(got), err)
		}
		for n := range got {
			if got[n].ID != want[n] {
				t.Fatalf("at %d: %+v", n, got[n])
			}
		}
	})

	t.Run("finds an invitation by its token, and those of an email in every team", func(t *testing.T) {
		r := build(t)
		tm, other := create(t, r, "acme"), create(t, r, "other")
		a, b, link := byEmail(tm, "bob@acme.test", start), byEmail(other, "bob@acme.test", start.Add(time.Minute)), byLink(tm, "link", start)
		b.TokenHash = nil
		gone := byEmail(tm, "bob@acme.test", start)
		gone.State, gone.TokenHash = team.InvitationRevoked, nil
		add(t, r, a, b, link, gone)
		if got, err := r.FindInvitationByToken(ctx, team.HashInvitationToken("link")); err != nil || got.ID != link.ID {
			t.Fatalf("%+v %v", got, err)
		}
		for _, hash := range [][]byte{team.HashInvitationToken("unknown"), nil} {
			_, err := r.FindInvitationByToken(ctx, hash)
			wantType(t, err, errx.TypeNotFound)
		}
		if got, err := r.InvitationsFor(ctx, "bob@acme.test"); err != nil || len(got) != 2 || got[0].ID != b.ID || got[1].ID != a.ID {
			t.Fatalf("%+v %v", got, err)
		}
		if got, err := r.InvitationsFor(ctx, ""); err != nil || len(got) != 0 {
			t.Fatalf("a link is of no email: %+v %v", got, err)
		}
	})

	t.Run("whoever was taken out is barred until they return", func(t *testing.T) {
		r := build(t)
		tm, other, user := create(t, r, "acme"), create(t, r, "other"), identity.NewUserID()
		const email = "bob@acme.test"
		check := func(want bool) {
			t.Helper()
			m, err := r.Member(ctx, tm.Tenant, user)
			if err != nil || m.Barred != want {
				t.Fatalf("%+v %v", m, err)
			}
			if got, err := r.Barred(ctx, tm.Tenant, email); err != nil || got != want {
				t.Fatalf("email: %v %v", got, err)
			}
		}
		if _, err := r.Join(ctx, tm.Tenant, user, start, false); err != nil {
			t.Fatal(err)
		}
		if err := r.Bar(ctx, tm.Tenant, user, email); err != nil { // still in
			t.Fatal(err)
		}
		check(false)
		if err := r.Leave(ctx, tm.Tenant, user, start.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		check(false)
		if err := r.Bar(ctx, tm.Tenant, user, email); err != nil {
			t.Fatal(err)
		}
		check(true)
		if got, err := r.Barred(ctx, other.Tenant, email); err != nil || got {
			t.Fatalf("in another team: %v %v", got, err)
		}
		if _, err := r.Join(ctx, tm.Tenant, user, start.Add(2*time.Hour), false); err != nil {
			t.Fatal(err)
		}
		check(false)
		if got, err := r.Barred(ctx, tm.Tenant, ""); err != nil || got {
			t.Fatalf("no email: %v %v", got, err)
		}
	})
}
