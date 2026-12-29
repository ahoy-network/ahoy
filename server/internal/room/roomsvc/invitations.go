package roomsvc

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"slices"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/team"
)

func roleOrMember(r room.Role) room.Role {
	if r == "" {
		return room.RoleMember
	}
	return r
}

// InviteByLink makes a link for people of the team.
func (s *Service) InviteByLink(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID, input room.InviteByLink) (room.IssuedInvitation, error) {
	if err := input.Validate(); err != nil {
		return room.IssuedInvitation{}, err
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return room.IssuedInvitation{}, errx.Wrap(err, "random token", errx.TypeInternal)
	}
	token := base64.RawURLEncoding.EncodeToString(secret)
	days := input.Days
	if days == 0 {
		days = room.DefaultLinkDays
	}
	at := s.now()
	inv := room.Invitation{
		ID: identity.NewInvitationID(), Tenant: tenant, Room: id, Kind: room.InvitationLink, Role: roleOrMember(input.Role),
		TokenHash: room.HashInvitationToken(token), MaxUses: input.MaxUses,
		InvitedBy: user, CreatedAt: at, ExpiresAt: at.Add(time.Duration(days) * 24 * time.Hour),
	}
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		r, _, err := s.authorize(ctx, tenant, user, id, room.ActionManage)
		if err != nil {
			return err
		}
		return s.addInvitation(ctx, r, inv)
	})
	if err != nil {
		return room.IssuedInvitation{}, err
	}
	return s.issued(ctx, inv, token, "")
}

func (s *Service) addInvitation(ctx context.Context, r room.Room, inv room.Invitation) error {
	if err := s.repo.AddInvitation(ctx, inv); err != nil {
		return err
	}
	return s.events.Publish(ctx, room.NewInvitationCreated(r, inv))
}

func (s *Service) issued(ctx context.Context, inv room.Invitation, token string, delivery team.Delivery) (room.IssuedInvitation, error) {
	views, err := s.invitationViews(ctx, inv.Tenant, []room.Invitation{inv})
	if err != nil {
		return room.IssuedInvitation{}, err
	}
	return room.IssuedInvitation{InvitationView: views[0], Token: token, Delivery: delivery}, nil
}

// InviteByEmail invites someone to the team and, once in it, to the room.
func (s *Service) InviteByEmail(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID, input room.InviteByEmail) (room.IssuedInvitation, error) {
	if err := input.Validate(); err != nil {
		return room.IssuedInvitation{}, err
	}
	email := input.Address()
	var r room.Room
	allowed := func(ctx context.Context) error {
		var err error
		if r, _, err = s.authorize(ctx, tenant, user, id, room.ActionManage); err != nil {
			return err
		}
		waiting, err := s.repo.EmailInvitations(ctx, tenant, email)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(waiting, func(i room.Invitation) bool { return i.Room == id && i.Open(s.now()) }) {
			return errx.Conflict("this person is already invited to the channel: revoke that invitation to make another").WithDetail("field", "email")
		}
		return nil
	}
	if err := s.tx.Do(ctx, allowed); err != nil {
		return room.IssuedInvitation{}, err
	}
	invited, err := s.invitations.Invite(ctx, tenant, email, input.Guest)
	if err != nil {
		return room.IssuedInvitation{}, err
	}
	inv := room.Invitation{
		ID: identity.NewInvitationID(), Tenant: tenant, Room: id, Kind: room.InvitationEmail, Role: roleOrMember(input.Role),
		Email: email, TeamInvitation: invited.ID, Issued: invited.Token != "", MaxUses: 1, Guest: input.Guest,
		InvitedBy: user, CreatedAt: s.now(), ExpiresAt: invited.ExpiresAt,
	}
	if invited.Token != "" {
		inv.TokenHash = room.HashInvitationToken(invited.Token)
	}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if err := allowed(ctx); err != nil {
			return err
		}
		same, err := s.repo.SharingInvitation(ctx, tenant, invited.ID)
		if err != nil {
			return err
		}
		inv.Issued = inv.Issued || slices.ContainsFunc(same, func(i room.Invitation) bool { return i.Issued })
		return s.addInvitation(ctx, r, inv)
	})
	if err != nil {
		if invited.Token != "" {
			err = errors.Join(err, s.WithdrawFromTeam(context.WithoutCancel(ctx), tenant, []string{invited.ID}))
		}
		return room.IssuedInvitation{}, err
	}
	return s.issued(ctx, inv, invited.Token, invited.Delivery)
}

// Invitations returns the open ones, newest first.
func (s *Service) Invitations(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID, page query.Pagination) (query.Paginated[room.InvitationView], error) {
	none := query.Paginated[room.InvitationView]{}
	r, err := s.repo.Find(ctx, tenant, id)
	if err != nil {
		return none, err
	}
	me, err := s.repo.FindPerson(ctx, tenant, id, user)
	if err != nil {
		return none, s.outside(ctx, r, user, err)
	}
	role, err := s.rank(ctx, tenant, user, me.Role)
	if err != nil {
		return none, err
	}
	if !r.Can(role, room.ActionManage) {
		return none, errx.Forbidden("your role in this channel does not allow it")
	}
	res, err := s.repo.OpenInvitations(ctx, tenant, id, s.now(), page.Normalize())
	if err != nil {
		return none, err
	}
	views, err := s.invitationViews(ctx, tenant, res.Items)
	return query.Paginated[room.InvitationView]{Items: views, Page: res.Page}, err
}

func (s *Service) invitationViews(ctx context.Context, tenant identity.TenantID, invitations []room.Invitation) ([]room.InvitationView, error) {
	who := make([]room.Participant, len(invitations))
	for i, inv := range invitations {
		who[i] = room.Participant{User: inv.InvitedBy}
	}
	names, err := s.Names(ctx, tenant, who)
	if err != nil {
		return nil, err
	}
	out := make([]room.InvitationView, len(invitations))
	for i, inv := range invitations {
		out[i] = room.InvitationView{Invitation: inv, Inviter: names[who[i]]}
	}
	return out, nil
}

// RenewInvitation gives an invitation by email another token and more time.
func (s *Service) RenewInvitation(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID, invitation identity.InvitationID) (room.IssuedInvitation, error) {
	var inv room.Invitation
	waiting := func(ctx context.Context) error {
		var err error
		if _, inv, err = s.managed(ctx, tenant, user, id, invitation); err != nil {
			return err
		}
		if inv.Kind != room.InvitationEmail || inv.Spent() {
			return errx.Conflict("this invitation cannot be sent again: make another")
		}
		return nil
	}
	if err := s.tx.Do(ctx, waiting); err != nil {
		return room.IssuedInvitation{}, err
	}
	again, err := s.invitations.Reissue(ctx, tenant, inv.TeamInvitation)
	if err != nil {
		return room.IssuedInvitation{}, err
	}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if err := waiting(ctx); err != nil {
			return err
		}
		inv.TokenHash, inv.ExpiresAt = room.HashInvitationToken(again.Token), again.ExpiresAt
		return s.repo.UpdateInvitation(ctx, inv)
	})
	if err != nil {
		return room.IssuedInvitation{}, err
	}
	return s.issued(ctx, inv, again.Token, again.Delivery)
}

// managed returns an invitation to a room that user manages, under its lock.
func (s *Service) managed(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID, invitation identity.InvitationID) (room.Room, room.Invitation, error) {
	r, _, err := s.authorize(ctx, tenant, user, id, room.ActionManage)
	if err != nil {
		return room.Room{}, room.Invitation{}, err
	}
	inv, err := s.repo.FindInvitation(ctx, tenant, invitation)
	if err == nil && inv.Room != id {
		err = errx.NotFound("invitation not found")
	}
	return r, inv, err
}

// RevokeInvitation ends an invitation.
func (s *Service) RevokeInvitation(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID, invitation identity.InvitationID) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		r, inv, err := s.managed(ctx, tenant, user, id, invitation)
		if err != nil {
			return err
		}
		if inv.Spent() {
			return nil
		}
		at := s.now()
		inv.RevokedAt = &at
		if err := s.repo.UpdateInvitation(ctx, inv); err != nil {
			return err
		}
		return s.events.Publish(ctx, room.NewInvitationRevoked(r, inv, user, at))
	})
}

// WithdrawFromTeam revokes the invitations to the team that no room needs.
func (s *Service) WithdrawFromTeam(ctx context.Context, tenant identity.TenantID, teamInvitations []string) error {
	for _, id := range teamInvitations {
		same, err := s.repo.SharingInvitation(ctx, tenant, id)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(same, func(i room.Invitation) bool { return !i.Spent() }) {
			continue
		}
		if err := s.invitations.Revoke(ctx, tenant, id); err != nil {
			return err
		}
	}
	return nil
}

// Redeem lets user into the room the token is for.
func (s *Service) Redeem(ctx context.Context, tenant identity.TenantID, user identity.UserID, token string) (room.View, error) {
	inv, err := s.repo.FindInvitationByToken(ctx, tenant, room.HashInvitationToken(token))
	if isNotFound(err) {
		return room.View{}, team.ErrInvalidInvitation()
	}
	if err != nil {
		return room.View{}, err
	}
	if _, err := s.repo.FindPerson(ctx, tenant, inv.Room, user); err == nil {
		return s.Get(ctx, tenant, user, inv.Room)
	} else if !isNotFound(err) {
		return room.View{}, err
	}
	if err := s.redeem(ctx, inv, user); err != nil {
		return room.View{}, err
	}
	return s.Get(ctx, tenant, user, inv.Room)
}

// RedeemAccepted lets user into every room that invited their email.
func (s *Service) RedeemAccepted(ctx context.Context, tenant identity.TenantID, user identity.UserID, email string) error {
	if email == "" {
		return nil
	}
	waiting, err := s.repo.EmailInvitations(ctx, tenant, room.InviteByEmail{Email: email}.Address())
	if err != nil {
		return err
	}
	for _, inv := range waiting {
		if err := s.redeem(ctx, inv, user); err != nil && !isNotFound(err) {
			return err
		}
	}
	return nil
}

// redeem uses inv, as it is under the lock of its room. An email invitation is
// only for whoever accepted it in the identity provider: having the same email
// is not enough.
func (s *Service) redeem(ctx context.Context, inv room.Invitation, user identity.UserID) error {
	if !inv.Redeemable(s.now()) {
		return team.ErrInvalidInvitation()
	}
	if inv.Kind == room.InvitationEmail {
		by, err := s.invitations.AcceptedBy(ctx, inv.Tenant, inv.TeamInvitation)
		if err != nil {
			return err
		}
		if by != user {
			return team.ErrInvalidInvitation()
		}
	} else if guest, err := s.guests.IsGuest(ctx, inv.Tenant, user); err != nil {
		return err
	} else if guest {
		return errx.Forbidden("this link is for the members of the server: ask whoever manages the channel to add you")
	}
	role, err := s.rank(ctx, inv.Tenant, user, inv.Role)
	if err != nil {
		return err
	}
	return s.tx.Do(ctx, func(ctx context.Context) error {
		r, err := s.repo.Lock(ctx, inv.Tenant, inv.Room)
		if err != nil {
			return err
		}
		inv, err := s.repo.FindInvitation(ctx, inv.Tenant, inv.ID)
		if err != nil {
			return err
		}
		if _, err = s.repo.FindPerson(ctx, r.Tenant, r.ID, user); err != nil && !isNotFound(err) {
			return err
		}
		inside := err == nil
		if inside && (inv.Kind == room.InvitationLink || inv.Spent()) {
			return nil
		}
		if !inv.Redeemable(s.now()) {
			return team.ErrInvalidInvitation()
		}
		inv.Uses++
		if err := s.repo.UpdateInvitation(ctx, inv); err != nil || inside {
			return err
		}
		m := s.person(r, user, inv.Tenant, role, user)
		if err := s.repo.AddMember(ctx, m); err != nil {
			return err
		}
		return s.events.Publish(ctx, room.NewInvitationUsed(r, inv, user, m.JoinedAt), room.NewMemberAdded(r, m))
	})
}
