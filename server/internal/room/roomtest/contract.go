// Package roomtest holds the Repository contract suite run against every
// adapter (in-memory and Postgres), so they cannot drift apart.
package roomtest

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

var at = time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)

func code(err error) errx.Type {
	var ex *errx.Error
	if errors.As(err, &ex) {
		return ex.Type
	}
	return ""
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func want(t *testing.T, typ errx.Type, err error) {
	t.Helper()
	if code(err) != typ {
		t.Fatalf("want %s, got %v", typ, err)
	}
}

func newRoom(tenant identity.TenantID, slug string, v room.Visibility) room.Room {
	return room.New(tenant, room.Settings{Slug: slug, Name: "Room " + slug, Topic: "About " + slug, Visibility: v}, at)
}

func person(r room.Room, user identity.UserID, role room.Role) room.Member {
	return room.Member{
		ID: identity.NewMemberID(), Tenant: r.Tenant, Room: r.ID, Kind: room.KindPerson, MemberTenant: r.Tenant,
		User: user, Role: role, AddedBy: user, JoinedAt: at,
	}
}

func agent(r room.Room, owner identity.UserID, role room.Role) room.Member {
	m := person(r, owner, role)
	m.Kind, m.Workspace = room.KindAgent, identity.NewWorkspaceID()
	return m
}

func slugs(p query.Paginated[room.View]) string {
	out := ""
	for _, v := range p.Items {
		out += v.Slug + " "
	}
	return out
}

// RunRepositoryContract exercises a room.Repository.
func RunRepositoryContract(t *testing.T, newRepo func(t *testing.T) room.Repository) {
	ctx := context.Background()
	tenant, other := identity.NewTenantID(), identity.NewTenantID()
	ann, bob := identity.NewUserID(), identity.NewUserID()

	// setup stores a private room owned by ann.
	setup := func(t *testing.T) (room.Repository, room.Room, room.Member) {
		repo := newRepo(t)
		r := newRoom(tenant, "launch", room.VisibilityPrivate)
		ok(t, repo.Create(ctx, r))
		owner := person(r, ann, room.RoleOwner)
		ok(t, repo.AddMember(ctx, owner))
		return repo, r, owner
	}

	t.Run("round trip", func(t *testing.T) {
		repo, r, owner := setup(t)
		got, err := repo.Lock(ctx, tenant, r.ID)
		ok(t, err)
		if got.Settings != r.Settings || got.ID != r.ID || got.Tenant != tenant || !got.CreatedAt.Equal(at) {
			t.Fatalf("room: %+v", got)
		}
		m, err := repo.FindMember(ctx, tenant, r.ID, owner.ID)
		ok(t, err)
		if !m.JoinedAt.Equal(at) {
			t.Fatalf("joined at %v", m.JoinedAt)
		}
		m.JoinedAt = owner.JoinedAt
		if m != owner {
			t.Fatalf("member: %+v, want %+v", m, owner)
		}
	})

	t.Run("slug is unique in the tenant", func(t *testing.T) {
		repo, r, _ := setup(t)
		want(t, errx.TypeConflict, repo.Create(ctx, newRoom(tenant, r.Slug, room.VisibilityTeam)))
		ok(t, repo.Create(ctx, newRoom(other, r.Slug, room.VisibilityTeam)))
		second := newRoom(tenant, "second", room.VisibilityTeam)
		ok(t, repo.Create(ctx, second))
		second.Slug = r.Slug
		want(t, errx.TypeConflict, repo.Update(ctx, second))
	})

	t.Run("update", func(t *testing.T) {
		repo, r, _ := setup(t)
		r.Settings = room.Settings{
			Slug: "ship", Name: "Ship", Visibility: room.VisibilityTeam, JoinPolicy: room.JoinOpen, WakeMode: room.WakeInbox, AgentsPaused: true,
			ContextRequiresApproval: true,
		}
		r.UpdatedAt = at.Add(time.Hour)
		ok(t, repo.Update(ctx, r))
		got, err := repo.Lock(ctx, tenant, r.ID)
		ok(t, err)
		if got.Settings != r.Settings || !got.UpdatedAt.Equal(r.UpdatedAt) {
			t.Fatalf("updated: %+v", got)
		}
	})

	t.Run("default rooms", func(t *testing.T) {
		repo, tenant, other := newRepo(t), identity.NewTenantID(), identity.NewTenantID()
		if empty, err := repo.Empty(ctx, tenant); err != nil || !empty {
			t.Fatalf("%v %v", empty, err)
		}
		b, a, plain := newRoom(tenant, "b", room.VisibilityTeam), newRoom(tenant, "a", room.VisibilityTeam), newRoom(tenant, "plain", room.VisibilityTeam)
		a.Default = true
		for _, r := range []room.Room{b, a, plain} {
			ok(t, repo.Create(ctx, r))
		}
		b.Default = true
		ok(t, repo.Update(ctx, b))
		got, err := repo.Defaults(ctx, tenant)
		if err != nil || len(got) != 2 || got[0].ID != a.ID || got[1].ID != b.ID || !got[0].Default {
			t.Fatalf("%+v %v", got, err)
		}
		if empty, err := repo.Empty(ctx, tenant); err != nil || empty {
			t.Fatalf("%v %v", empty, err)
		}
		if got, err := repo.Defaults(ctx, other); err != nil || len(got) != 0 {
			t.Fatalf("another team: %+v %v", got, err)
		}
	})

	t.Run("find many", func(t *testing.T) {
		repo, r, _ := setup(t)
		second := newRoom(tenant, "second", room.VisibilityTeam)
		ok(t, repo.Create(ctx, second))
		ids := []identity.RoomID{r.ID, identity.NewRoomID()}
		found, err := repo.FindMany(ctx, tenant, ids)
		if err != nil || len(found) != 1 || found[0].ID != r.ID || found[0].Settings != r.Settings {
			t.Fatalf("want only the first room, got %+v %v", found, err)
		}
		if found, err = repo.FindMany(ctx, other, ids); err != nil || len(found) != 0 {
			t.Fatalf("leaked: %+v %v", found, err)
		}
	})

	t.Run("another tenant finds nothing", func(t *testing.T) {
		repo, r, owner := setup(t)
		foreign := r
		foreign.Tenant = other
		_, err := repo.Lock(ctx, other, r.ID)
		want(t, errx.TypeNotFound, err)
		_, err = repo.View(ctx, other, ann, r.ID)
		want(t, errx.TypeNotFound, err)
		_, err = repo.FindMember(ctx, other, r.ID, owner.ID)
		want(t, errx.TypeNotFound, err)
		_, err = repo.FindPerson(ctx, other, r.ID, ann)
		want(t, errx.TypeNotFound, err)
		want(t, errx.TypeNotFound, repo.Update(ctx, foreign))
		want(t, errx.TypeNotFound, repo.UpdateRole(ctx, other, owner.ID, room.RoleAdmin))
		want(t, errx.TypeNotFound, repo.RemoveMember(ctx, other, owner.ID))
		want(t, errx.TypeNotFound, repo.Delete(ctx, other, r.ID))
		rooms, err := repo.List(ctx, other, ann, room.Filter{Kind: room.KindRoom}, query.Pagination{})
		ok(t, err)
		members, err := repo.Members(ctx, other, r.ID, query.Pagination{})
		ok(t, err)
		agents, err := repo.AgentsOf(ctx, other, r.ID, ann)
		ok(t, err)
		if rooms.Page.Total+len(rooms.Items)+members.Page.Total+len(members.Items)+len(agents) != 0 {
			t.Fatalf("leaked: %+v %+v %+v", rooms, members, agents)
		}
	})

	t.Run("a member of another room is not found", func(t *testing.T) {
		repo, _, owner := setup(t)
		second := newRoom(tenant, "second", room.VisibilityTeam)
		ok(t, repo.Create(ctx, second))
		_, err := repo.FindMember(ctx, tenant, second.ID, owner.ID)
		want(t, errx.TypeNotFound, err)
	})

	t.Run("views", func(t *testing.T) {
		repo, private, _ := setup(t)
		ok(t, repo.AddMember(ctx, agent(private, ann, room.RoleMember)))
		team := newRoom(tenant, "all-hands", room.VisibilityTeam)
		ok(t, repo.Create(ctx, team))
		ok(t, repo.AddMember(ctx, person(team, bob, room.RoleOwner)))

		v, err := repo.View(ctx, tenant, ann, private.ID)
		ok(t, err)
		if v.Role != room.RoleOwner || v.People != 1 || v.Agents != 1 || v.Settings != private.Settings {
			t.Fatalf("ann's view: %+v", v)
		}
		_, err = repo.View(ctx, tenant, bob, private.ID)
		want(t, errx.TypeNotFound, err)
		if v, err = repo.View(ctx, tenant, ann, team.ID); err != nil || v.Role != "" {
			t.Fatalf("a team room from outside: %+v %v", v, err)
		}

		yes, no := true, false
		for _, tc := range []struct {
			viewer identity.UserID
			joined *bool
			want   string
		}{
			{ann, nil, "all-hands launch "}, {ann, &yes, "launch "}, {ann, &no, "all-hands "},
			{bob, nil, "all-hands "}, {bob, &no, ""},
		} {
			got, err := repo.List(ctx, tenant, tc.viewer, room.Filter{Kind: room.KindRoom, Joined: tc.joined}, query.Pagination{})
			ok(t, err)
			if slugs(got) != tc.want || got.Page.Total != len(got.Items) || got.Items == nil {
				t.Errorf("list: got %q total %d, want %q", slugs(got), got.Page.Total, tc.want)
			}
		}
		second, err := repo.List(ctx, tenant, ann, room.Filter{Kind: room.KindRoom}, query.Pagination{Limit: 1, Offset: 1})
		ok(t, err)
		if slugs(second) != "launch " || second.Page.Total != 2 {
			t.Fatalf("second page: %+v", second)
		}
	})

	t.Run("a direct message changes its key", func(t *testing.T) {
		repo, _, _ := setup(t)
		key := room.OpenDM{User: bob}.Key(room.Participant{User: ann})
		dm, taken := room.NewDM(tenant, key, at), room.NewDM(tenant, "agent:other", at)
		ok(t, repo.Create(ctx, dm))
		ok(t, repo.Create(ctx, taken))
		want(t, errx.TypeConflict, repo.SetDMKey(ctx, tenant, dm.ID, taken.DMKey))
		want(t, errx.TypeNotFound, repo.SetDMKey(ctx, other, dm.ID, "agent:x"))
		want(t, errx.TypeNotFound, repo.SetDMKey(ctx, tenant, identity.NewRoomID(), "agent:x"))
		ok(t, repo.SetDMKey(ctx, tenant, dm.ID, dm.Released()))
		got, err := repo.Find(ctx, tenant, dm.ID)
		ok(t, err)
		if got.DMKey != dm.Released() || got.Between() != dm.Between() {
			t.Fatalf("released: %+v", got)
		}
		_, err = repo.FindDM(ctx, tenant, key)
		want(t, errx.TypeNotFound, err)
		ok(t, repo.Create(ctx, room.NewDM(tenant, key, at))) // the key is free again
	})

	t.Run("direct messages", func(t *testing.T) {
		repo, _, _ := setup(t)
		key := room.OpenDM{User: bob}.Key(room.Participant{User: ann})
		older, dm := room.NewDM(tenant, "agent:x", at.Add(-time.Hour)), room.NewDM(tenant, key, at)
		for _, r := range []room.Room{older, dm} { // no slug, and that is no conflict
			ok(t, repo.Create(ctx, r))
			ok(t, repo.AddMember(ctx, person(r, ann, room.RoleMember)))
		}
		ok(t, repo.AddMember(ctx, person(dm, bob, room.RoleMember)))
		want(t, errx.TypeConflict, repo.Create(ctx, room.NewDM(tenant, key, at)))
		ok(t, repo.Create(ctx, room.NewDM(other, key, at)))

		got, err := repo.FindDM(ctx, tenant, key)
		ok(t, err)
		if got.ID != dm.ID || got.Kind != room.KindDM || got.DMKey != key || got.Visibility != room.VisibilityPrivate {
			t.Fatalf("found: %+v", got)
		}
		_, err = repo.FindDM(ctx, tenant, "people:nobody")
		want(t, errx.TypeNotFound, err)

		list, err := repo.List(ctx, tenant, ann, room.Filter{Kind: room.KindDM}, query.Pagination{})
		ok(t, err)
		if list.Page.Total != 2 || len(list.Items) != 2 || list.Items[0].ID != dm.ID || list.Items[1].ID != older.ID {
			t.Fatalf("newest first: %+v", list)
		}
		rooms, err := repo.List(ctx, tenant, ann, room.Filter{Kind: room.KindRoom}, query.Pagination{})
		ok(t, err)
		if len(rooms.Items) != 1 || rooms.Items[0].Kind != room.KindRoom {
			t.Fatalf("rooms: %+v", rooms)
		}
	})

	t.Run("who is where", func(t *testing.T) {
		repo, r, owner := setup(t)
		second := newRoom(tenant, "second", room.VisibilityPrivate)
		ok(t, repo.Create(ctx, second))
		b, bot := person(second, bob, room.RoleOwner), agent(r, ann, room.RoleMember)
		ok(t, repo.AddMember(ctx, b))
		ok(t, repo.AddMember(ctx, bot))

		_, err := repo.Find(ctx, tenant, r.ID)
		ok(t, err)
		_, err = repo.Find(ctx, other, r.ID)
		want(t, errx.TypeNotFound, err)

		m, err := repo.FindAgent(ctx, tenant, r.ID, bot.Workspace)
		if err != nil || m.ID != bot.ID || m.OwnerRole != room.RoleOwner {
			t.Fatalf("agent: %+v %v", m, err)
		}
		_, err = repo.FindAgent(ctx, tenant, second.ID, bot.Workspace)
		want(t, errx.TypeNotFound, err)

		_, err = repo.Shared(ctx, tenant, bob, bot.Workspace)
		want(t, errx.TypeNotFound, err)
		ok(t, repo.AddMember(ctx, person(r, bob, room.RoleObserver)))
		if m, err = repo.Shared(ctx, tenant, bob, bot.Workspace); err != nil || m.User != ann {
			t.Fatalf("shared: %+v %v", m, err)
		}
		_, err = repo.Shared(ctx, other, bob, bot.Workspace)
		want(t, errx.TypeNotFound, err)

		mine, err := repo.MembershipsOf(ctx, tenant, ann)
		if err != nil || len(mine) != 1 || mine[0].ID != owner.ID {
			t.Fatalf("only the person's own: %+v %v", mine, err)
		}
		if mine, err = repo.MembershipsOf(ctx, other, ann); err != nil || len(mine) != 0 {
			t.Fatalf("leaked: %+v %v", mine, err)
		}

		agentIn, err := repo.MembershipsOfAgent(ctx, tenant, bot.Workspace)
		if err != nil || len(agentIn) != 1 || agentIn[0].ID != bot.ID || agentIn[0].OwnerRole != room.RoleOwner {
			t.Fatalf("the agent's own: %+v %v", agentIn, err)
		}
		if agentIn, err = repo.MembershipsOfAgent(ctx, other, bot.Workspace); err != nil || len(agentIn) != 0 {
			t.Fatalf("leaked: %+v %v", agentIn, err)
		}

		in, err := repo.PeopleIn(ctx, tenant, second.ID, []identity.UserID{ann, bob, identity.NewUserID()})
		if err != nil || len(in) != 1 || in[0] != bob {
			t.Fatalf("people in: %v %v", in, err)
		}
		if in, err = repo.PeopleIn(ctx, tenant, second.ID, nil); err != nil || len(in) != 0 {
			t.Fatalf("nobody: %v %v", in, err)
		}
		if in, err = repo.PeopleIn(ctx, other, second.ID, []identity.UserID{bob}); err != nil || len(in) != 0 {
			t.Fatalf("leaked: %v %v", in, err)
		}

		all, err := repo.MembersOf(ctx, tenant, []identity.RoomID{r.ID, second.ID})
		if err != nil || len(all) != 4 || all[3].ID != bot.ID {
			t.Fatalf("members of both: %+v %v", all, err)
		}
		if all, err = repo.MembersOf(ctx, other, []identity.RoomID{r.ID, second.ID}); err != nil || len(all) != 0 {
			t.Fatalf("leaked: %+v %v", all, err)
		}
	})

	t.Run("nobody is in twice", func(t *testing.T) {
		repo, r, _ := setup(t)
		want(t, errx.TypeConflict, repo.AddMember(ctx, person(r, ann, room.RoleMember)))
		a := agent(r, ann, room.RoleMember)
		ok(t, repo.AddMember(ctx, a))
		again := a
		again.ID = identity.NewMemberID()
		want(t, errx.TypeConflict, repo.AddMember(ctx, again))
		ok(t, repo.AddMember(ctx, agent(r, ann, room.RoleMember))) // another agent of the same owner
	})

	t.Run("one owner at a time", func(t *testing.T) {
		repo, r, owner := setup(t)
		b := person(r, bob, room.RoleMember)
		ok(t, repo.AddMember(ctx, b))
		want(t, errx.TypeConflict, repo.UpdateRole(ctx, tenant, b.ID, room.RoleOwner))
		ok(t, repo.UpdateRole(ctx, tenant, owner.ID, room.RoleAdmin))
		ok(t, repo.UpdateRole(ctx, tenant, b.ID, room.RoleOwner))
		m, err := repo.FindPerson(ctx, tenant, r.ID, bob)
		if err != nil || m.Role != room.RoleOwner {
			t.Fatalf("bob: %+v %v", m, err)
		}
	})

	t.Run("what reaches an agent", func(t *testing.T) {
		repo, r, _ := setup(t)
		m := agent(r, ann, room.RoleMember)
		m.Hears = room.HearsNotices
		ok(t, repo.AddMember(ctx, m))
		hears := func(want room.Hears) {
			t.Helper()
			got, err := repo.FindMember(ctx, tenant, r.ID, m.ID)
			if err != nil || got.Hears != want {
				t.Fatalf("got %+v %v, want %q", got, err, want)
			}
		}
		hears(room.HearsNotices)
		ok(t, repo.UpdateHears(ctx, tenant, m.ID, room.HearsAll))
		hears(room.HearsAll)
		want(t, errx.TypeNotFound, repo.UpdateHears(ctx, other, m.ID, room.HearsRoom))
		hears(room.HearsAll)
	})

	t.Run("where an agent writes without review", func(t *testing.T) {
		repo, r, _ := setup(t)
		m := agent(r, ann, room.RoleMember)
		ok(t, repo.AddMember(ctx, m))
		trusted := func(want bool) {
			t.Helper()
			got, err := repo.FindAgent(ctx, tenant, r.ID, m.Workspace)
			if err != nil || got.Trusted != want {
				t.Fatalf("got %+v %v, want %v", got, err, want)
			}
		}
		trusted(false)
		ok(t, repo.UpdateTrusted(ctx, tenant, m.ID, true))
		trusted(true)
		want(t, errx.TypeNotFound, repo.UpdateTrusted(ctx, other, m.ID, false))
		trusted(true)
	})

	t.Run("members are ordered and agents know their owner's role", func(t *testing.T) {
		repo, r, owner := setup(t)
		bot, b := agent(r, bob, room.RoleMember), person(r, bob, room.RoleObserver)
		for _, m := range []room.Member{bot, b} {
			ok(t, repo.AddMember(ctx, m))
		}
		got, err := repo.Members(ctx, tenant, r.ID, query.Pagination{})
		ok(t, err)
		if len(got.Items) != 3 || got.Items[0].ID != owner.ID || got.Items[1].ID != b.ID || got.Items[2].ID != bot.ID {
			t.Fatalf("order: %+v", got.Items)
		}
		if a := got.Items[2]; a.OwnerRole != room.RoleObserver || a.EffectiveRole() != room.RoleObserver || a.Workspace != bot.Workspace {
			t.Fatalf("agent: %+v", a)
		}
		page, err := repo.Members(ctx, tenant, r.ID, query.Pagination{Limit: 1, Offset: 1})
		ok(t, err)
		if page.Page.Total != 3 || len(page.Items) != 1 || page.Items[0].ID != b.ID {
			t.Fatalf("page: %+v", page)
		}
		agents, err := repo.AgentsOf(ctx, tenant, r.ID, bob)
		if err != nil || len(agents) != 1 || agents[0].ID != bot.ID {
			t.Fatalf("bob's agents: %+v %v", agents, err)
		}
	})

	t.Run("remove and delete", func(t *testing.T) {
		repo, r, owner := setup(t)
		b := person(r, bob, room.RoleMember)
		ok(t, repo.AddMember(ctx, b))
		ok(t, repo.RemoveMember(ctx, tenant, b.ID))
		want(t, errx.TypeNotFound, repo.RemoveMember(ctx, tenant, b.ID))
		ok(t, repo.Delete(ctx, tenant, r.ID))
		want(t, errx.TypeNotFound, repo.Delete(ctx, tenant, r.ID))
		_, err := repo.FindMember(ctx, tenant, r.ID, owner.ID)
		want(t, errx.TypeNotFound, err)
		ok(t, repo.Create(ctx, newRoom(tenant, r.Slug, room.VisibilityTeam))) // the slug is free again
	})

	t.Run("invitations", func(t *testing.T) {
		repo, r, _ := setup(t)
		link := room.Invitation{
			ID: identity.NewInvitationID(), Tenant: tenant, Room: r.ID, Kind: room.InvitationLink, Role: room.RoleMember,
			TokenHash: room.HashInvitationToken("one"), MaxUses: 2, InvitedBy: ann, CreatedAt: at, ExpiresAt: at.Add(time.Hour),
		}
		email := room.Invitation{
			ID: identity.NewInvitationID(), Tenant: tenant, Room: r.ID, Kind: room.InvitationEmail, Role: room.RoleObserver,
			Email: "bob@acme.test", TeamInvitation: "t1", Issued: true, MaxUses: 1,
			InvitedBy: ann, CreatedAt: at.Add(time.Minute), ExpiresAt: at.Add(2 * time.Hour),
		}
		ok(t, repo.AddInvitation(ctx, link))
		ok(t, repo.AddInvitation(ctx, email))

		got, err := repo.FindInvitationByToken(ctx, tenant, link.TokenHash)
		ok(t, err)
		if got.ID != link.ID || got.MaxUses != 2 || got.Role != link.Role || !got.ExpiresAt.Equal(link.ExpiresAt) || got.RevokedAt != nil {
			t.Fatalf("by token: %+v", got)
		}
		got, err = repo.FindInvitation(ctx, tenant, email.ID)
		ok(t, err)
		if got.Email != email.Email || got.TeamInvitation != "t1" || !got.Issued || len(got.TokenHash) != 0 {
			t.Fatalf("by id: %+v", got)
		}
		for name, find := range map[string]func() error{
			"another tenant's token": func() error { _, err := repo.FindInvitationByToken(ctx, other, link.TokenHash); return err },
			"another tenant's id":    func() error { _, err := repo.FindInvitation(ctx, other, link.ID); return err },
			"no token":               func() error { _, err := repo.FindInvitationByToken(ctx, tenant, nil); return err },
			"update elsewhere": func() error {
				moved := link
				moved.Tenant = other
				return repo.UpdateInvitation(ctx, moved)
			},
		} {
			if code(find()) != errx.TypeNotFound {
				t.Errorf("%s should not be found", name)
			}
		}

		open := func(when time.Time) string {
			res, err := repo.OpenInvitations(ctx, tenant, r.ID, when, query.Pagination{})
			ok(t, err)
			out := ""
			for _, i := range res.Items {
				out += string(i.Kind) + " "
			}
			if res.Page.Total != len(res.Items) {
				t.Errorf("total %d of %d", res.Page.Total, len(res.Items))
			}
			return out
		}
		if got := open(at); got != "email link " {
			t.Fatalf("open: %q", got)
		}
		if got := open(at.Add(time.Hour)); got != "email " {
			t.Fatalf("after the link expires: %q", got)
		}
		if got := open(at.Add(3 * time.Hour)); got != "email " {
			t.Fatalf("whoever accepted the email in time can still enter: %q", got)
		}

		waiting := func() (emails, sharing, issued int) {
			a, err := repo.EmailInvitations(ctx, tenant, email.Email)
			ok(t, err)
			b, err := repo.SharingInvitation(ctx, tenant, "t1")
			ok(t, err)
			c, err := repo.IssuedFor(ctx, tenant, r.ID)
			ok(t, err)
			return len(a), len(b), len(c)
		}
		if a, b, c := waiting(); a != 1 || b != 1 || c != 1 {
			t.Fatalf("waiting: %d %d %d", a, b, c)
		}
		email.TokenHash, email.ExpiresAt = room.HashInvitationToken("two"), at.Add(3*time.Hour)
		ok(t, repo.UpdateInvitation(ctx, email))
		if got, err := repo.FindInvitationByToken(ctx, tenant, email.TokenHash); err != nil || got.ID != email.ID || !got.ExpiresAt.Equal(email.ExpiresAt) {
			t.Fatalf("with another token: %+v %v", got, err)
		}
		email.Uses = 1
		ok(t, repo.UpdateInvitation(ctx, email))
		if a, b, c := waiting(); a != 0 || b != 1 || c != 0 {
			t.Fatalf("once used: %d %d %d", a, b, c)
		}
		revoked := at.Add(time.Minute)
		link.RevokedAt = &revoked
		ok(t, repo.UpdateInvitation(ctx, link))
		if got := open(at); got != "" {
			t.Fatalf("used or revoked: %q", got)
		}

		ok(t, repo.Delete(ctx, tenant, r.ID))
		_, err = repo.FindInvitation(ctx, tenant, link.ID)
		want(t, errx.TypeNotFound, err)
	})

	t.Run("who creates rooms", func(t *testing.T) {
		repo := newRepo(t)
		has := func(tenant identity.TenantID, want room.Creation) {
			t.Helper()
			if got, err := repo.Creation(ctx, tenant); err != nil || got.Who != want.Who || !slices.Equal(got.People, want.People) {
				t.Fatalf("got %+v, want %+v: %v", got, want, err)
			}
		}
		has(tenant, room.DefaultCreation())
		for _, c := range []room.Creation{
			{Who: room.CreatorsChosen, People: []identity.UserID{bob, ann}}, {Who: room.CreatorsAdmins, People: []identity.UserID{bob}}, {Who: room.CreatorsEveryone},
		} {
			ok(t, repo.SaveCreation(ctx, tenant, c))
			has(tenant, c)
			has(other, room.DefaultCreation())
		}
	})

	t.Run("owners except", func(t *testing.T) {
		repo, _, owner := setup(t)
		for _, tc := range []struct {
			tenant identity.TenantID
			users  []identity.UserID
			want   int
		}{{tenant, []identity.UserID{bob}, 1}, {tenant, nil, 1}, {tenant, []identity.UserID{ann, bob}, 0}, {other, nil, 0}} {
			got, err := repo.OwnersExcept(ctx, tc.tenant, tc.users)
			if err != nil || len(got) != tc.want || (tc.want == 1 && got[0].ID != owner.ID) {
				t.Errorf("except %v: %+v %v", tc.users, got, err)
			}
		}
	})
}
