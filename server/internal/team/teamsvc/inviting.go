package teamsvc

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/team"
)

// declinedFor is how long whoever proposed someone sees that it was declined.
const declinedFor = 30 * 24 * time.Hour

func isConflict(err error) bool {
	var ex *errx.Error
	return errors.As(err, &ex) && ex.Type == errx.TypeConflict
}

func administers(role string) bool {
	return role == permission.RoleOwner || role == permission.RoleAdmin
}

// roleNow is what someone is in the team, as the identity provider says now.
func (s *Service) roleNow(ctx context.Context, tenant identity.TenantID, user identity.UserID) (string, error) {
	everyone, err := s.directory.Colleagues(ctx, tenant)
	if err != nil {
		return "", err
	}
	role, in := roleOf(everyone, user)
	if !in {
		return "", team.ErrNoTeam()
	}
	return role, nil
}

// Door implements team.Inviting.
func (s *Service) Door(ctx context.Context, tenant identity.TenantID) (team.Door, error) {
	return s.repo.Door(ctx, tenant)
}

// SetDoor implements team.Inviting.
func (s *Service) SetDoor(ctx context.Context, tenant identity.TenantID, by identity.UserID, door team.Door) error {
	if err := door.Validate(); err != nil {
		return err
	}
	return s.alter(ctx, tenant, func(ctx context.Context, _ team.Team) error {
		everyone, err := s.manager(ctx, tenant, by)
		if err != nil {
			return err
		}
		before, err := s.repo.Door(ctx, tenant)
		if err != nil || before == door {
			return err
		}
		if err := s.repo.SetDoor(ctx, tenant, door); err != nil {
			return err
		}
		if door.Policy != team.InviteEveryone {
			err := s.closeAll(ctx, tenant, by, func(i team.Invitation) bool {
				role, _ := roleOf(everyone, i.InvitedBy)
				return i.Kind == team.InvitationLink && !administers(role)
			})
			if err != nil {
				return err
			}
		}
		return s.events.Publish(ctx, team.NewDoorChanged(tenant, by, door, s.now()))
	})
}

// inviter is someone who may invite in some way.
type inviter struct {
	boss     bool // administers the team
	policy   team.InvitePolicy
	everyone []team.Colleague
}

func (s *Service) inviter(ctx context.Context, tenant identity.TenantID, by identity.UserID) (inviter, error) {
	door, err := s.repo.Door(ctx, tenant)
	if err != nil {
		return inviter{}, err
	}
	if door.Paused {
		return inviter{}, team.ErrPaused()
	}
	everyone, err := s.directory.Colleagues(ctx, tenant)
	if err != nil {
		return inviter{}, err
	}
	role, in := roleOf(everyone, by)
	if !in {
		return inviter{}, team.ErrNoTeam()
	}
	out := inviter{boss: administers(role), policy: door.Policy, everyone: everyone}
	if !out.boss && (role != permission.RoleMember || door.Policy == team.InviteAdmins) {
		return inviter{}, errx.Forbidden("only the administrators of this server invite people")
	}
	return out, nil
}

// InviteByEmail implements team.Inviting.
func (s *Service) InviteByEmail(ctx context.Context, tenant identity.TenantID, by identity.UserID, input team.InviteByEmail) (team.IssuedInvitation, error) {
	if err := input.Validate(); err != nil {
		return team.IssuedInvitation{}, err
	}
	inv := team.Invitation{
		ID: identity.NewInvitationID(), Tenant: tenant, Kind: team.InvitationEmail, State: team.InvitationOpen,
		Email: team.Address(input.Email), Role: input.Role, Rooms: distinct(input.Rooms), Note: strings.TrimSpace(input.Note),
		MaxUses: 1, InvitedBy: by, CreatedAt: s.now(),
	}
	if inv.Role == "" {
		inv.Role = permission.RoleMember
	}
	return s.issuing(ctx, tenant, func(ctx context.Context, invited *team.Invited) (team.IssuedInvitation, error) {
		who, err := s.inviter(ctx, tenant, by)
		if err != nil {
			return team.IssuedInvitation{}, err
		}
		if inv.Role != permission.RoleMember && !who.boss {
			return team.IssuedInvitation{}, errx.Forbidden("only an administrator invites administrators")
		}
		if slices.ContainsFunc(who.everyone, func(c team.Colleague) bool { return team.Address(c.Email) == inv.Email }) {
			return team.IssuedInvitation{}, errx.Conflict("this person is already in the server").WithDetail("field", "email")
		}
		if err := s.clear(ctx, tenant, inv.Email); err != nil {
			return team.IssuedInvitation{}, err
		}
		// Only an administrator brings back someone who was taken out.
		barred, err := s.repo.Barred(ctx, tenant, inv.Email)
		if err != nil {
			return team.IssuedInvitation{}, err
		}
		if !who.boss && (barred || who.policy == team.InviteApproval) {
			inv.State = team.InvitationProposed
		} else if err := s.enroll(ctx, &inv, invited); err != nil {
			return team.IssuedInvitation{}, err
		}
		if err := s.repo.AddInvitation(ctx, inv); err != nil {
			return team.IssuedInvitation{}, err
		}
		return issued(inv, *invited), s.events.Publish(ctx, team.NewInvitationMade(inv))
	})
}

func issued(inv team.Invitation, i team.Invited) team.IssuedInvitation {
	return team.IssuedInvitation{Invitation: inv, Token: i.Token, Delivery: i.Delivery}
}

func distinct(rooms []identity.RoomID) []identity.RoomID {
	out := make([]identity.RoomID, 0, len(rooms))
	for _, r := range rooms {
		if !slices.Contains(out, r) {
			out = append(out, r)
		}
	}
	return out
}

// issuing runs a change that may ask the identity provider for an invitation,
// and withdraws the one it made when the change is not kept.
func (s *Service) issuing(ctx context.Context, tenant identity.TenantID, do func(context.Context, *team.Invited) (team.IssuedInvitation, error)) (team.IssuedInvitation, error) {
	var out team.IssuedInvitation
	var invited team.Invited
	err := s.alter(ctx, tenant, func(ctx context.Context, _ team.Team) error {
		var err error
		out, err = do(ctx, &invited)
		return err
	})
	if err != nil {
		if invited.Token != "" {
			err = errors.Join(err, s.recruitment.Revoke(context.WithoutCancel(ctx), tenant, invited.ID))
		}
		return team.IssuedInvitation{}, err
	}
	return out, nil
}

// enroll asks the identity provider for the invitation that inv goes with.
func (s *Service) enroll(ctx context.Context, inv *team.Invitation, invited *team.Invited) error {
	got, err := s.recruitment.Recruit(ctx, inv.Tenant, inv.Email, inv.Role)
	if err != nil {
		return err
	}
	*invited = got
	if err := sameRole(got, inv.Role); err != nil {
		return err
	}
	inv.ProviderID, inv.State = got.ID, team.InvitationOpen
	hold(inv, got)
	return nil
}

// sameRole refuses to share an invitation the person had before when it makes
// something else of them.
func sameRole(got team.Invited, role string) error {
	if got.Delivery != team.DeliveryPending || got.Role == role {
		return nil
	}
	as := "as " + got.Role
	if got.Role == "" {
		as = "with another role"
	}
	return errx.Conflict("this person is already invited to the server "+as+": revoke that invitation first").WithDetail("field", "email")
}

// hold makes inv the one that a token just issued opens.
func hold(inv *team.Invitation, i team.Invited) {
	inv.ExpiresAt, inv.TokenHash = i.ExpiresAt, nil
	if i.Token != "" {
		inv.TokenHash = team.HashInvitationToken(i.Token)
	}
}

// clear makes room for an invitation of an email: it refuses when there is one,
// and ends those that expired.
func (s *Service) clear(ctx context.Context, tenant identity.TenantID, email string) error {
	pending, err := s.repo.Invitations(ctx, tenant)
	if err != nil {
		return err
	}
	for _, i := range pending {
		if i.Email != email || i.State == team.InvitationDeclined {
			continue
		}
		if i.State == team.InvitationProposed {
			return errx.Conflict("this person is already proposed, and an administrator has to decide").WithDetail("field", "email")
		}
		if i.Usable(s.now()) {
			return errx.Conflict("this person is already invited").WithDetail("field", "email")
		}
		i.State = team.InvitationRevoked
		if err := s.repo.UpdateInvitation(ctx, i); err != nil {
			return err
		}
	}
	return nil
}

// InviteByLink implements team.Inviting.
func (s *Service) InviteByLink(ctx context.Context, tenant identity.TenantID, by identity.UserID, input team.InviteByLink) (team.IssuedInvitation, error) {
	if err := input.Validate(); err != nil {
		return team.IssuedInvitation{}, err
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return team.IssuedInvitation{}, errx.Wrap(err, "random token", errx.TypeInternal)
	}
	token := base64.RawURLEncoding.EncodeToString(secret)
	days, uses, at := input.Days, input.MaxUses, s.now()
	if days == 0 {
		days = team.DefaultLinkDays
	}
	if uses == 0 {
		uses = team.DefaultLinkUses
	}
	inv := team.Invitation{
		ID: identity.NewInvitationID(), Tenant: tenant, Kind: team.InvitationLink, State: team.InvitationOpen,
		TokenHash: team.HashInvitationToken(token), Role: permission.RoleMember, Rooms: distinct(input.Rooms), MaxUses: uses,
		InvitedBy: by, CreatedAt: at, ExpiresAt: at.Add(time.Duration(days) * 24 * time.Hour),
	}
	err := s.alter(ctx, tenant, func(ctx context.Context, _ team.Team) error {
		who, err := s.inviter(ctx, tenant, by)
		if err != nil {
			return err
		}
		if !who.boss && who.policy != team.InviteEveryone {
			return errx.Forbidden("only the administrators of this server make links: propose an email instead")
		}
		if err := s.repo.AddInvitation(ctx, inv); err != nil {
			return err
		}
		return s.events.Publish(ctx, team.NewInvitationMade(inv))
	})
	if err != nil {
		return team.IssuedInvitation{}, err
	}
	return team.IssuedInvitation{Invitation: inv, Token: token}, nil
}

// Pending implements team.Inviting.
func (s *Service) Pending(ctx context.Context, tenant identity.TenantID, by identity.UserID) ([]team.Invitation, error) {
	everyone, err := s.Colleagues(ctx, tenant)
	if err != nil {
		return nil, err
	}
	role, _ := roleOf(everyone, by)
	all, err := s.repo.Invitations(ctx, tenant)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(all, func(i team.Invitation) bool {
		if i.State == team.InvitationDeclined {
			return i.InvitedBy != by || s.now().Sub(i.CreatedAt) > declinedFor
		}
		live := i.State == team.InvitationProposed || i.Usable(s.now())
		return !live || (!administers(role) && i.InvitedBy != by)
	}), nil
}

// ToDecide implements team.Inviting.
func (s *Service) ToDecide(ctx context.Context, tenant identity.TenantID, by identity.UserID) (int, error) {
	all, err := s.repo.Invitations(ctx, tenant)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, i := range all {
		if i.State == team.InvitationProposed {
			n++
		}
	}
	if n == 0 {
		return 0, nil
	}
	everyone, err := s.Colleagues(ctx, tenant)
	if err != nil {
		return 0, err
	}
	if role, _ := roleOf(everyone, by); !administers(role) {
		return 0, nil
	}
	return n, nil
}

// Decide implements team.Inviting.
func (s *Service) Decide(ctx context.Context, tenant identity.TenantID, by identity.UserID, id identity.InvitationID, approve bool) (team.IssuedInvitation, error) {
	return s.issuing(ctx, tenant, func(ctx context.Context, invited *team.Invited) (team.IssuedInvitation, error) {
		if _, err := s.manager(ctx, tenant, by); err != nil {
			return team.IssuedInvitation{}, err
		}
		inv, err := s.repo.Invitation(ctx, tenant, id)
		if err != nil {
			return team.IssuedInvitation{}, err
		}
		if inv.State != team.InvitationProposed {
			if (approve && inv.State == team.InvitationOpen) || (!approve && inv.State == team.InvitationDeclined) {
				return issued(inv, team.Invited{}), nil
			}
			return team.IssuedInvitation{}, errx.Conflict("this proposal is already decided")
		}
		inv.DecidedBy = by
		if !approve {
			inv.State = team.InvitationDeclined
		} else {
			door, err := s.repo.Door(ctx, tenant)
			if err != nil {
				return team.IssuedInvitation{}, err
			}
			if door.Paused {
				return team.IssuedInvitation{}, team.ErrPaused()
			}
			if err := s.enroll(ctx, &inv, invited); err != nil {
				return team.IssuedInvitation{}, err
			}
		}
		if err := s.repo.UpdateInvitation(ctx, inv); err != nil {
			return team.IssuedInvitation{}, err
		}
		return issued(inv, *invited), s.events.Publish(ctx, team.NewInvitationDecided(inv, s.now()))
	})
}

// own returns an invitation to whoever may handle it. To anyone else it does not
// exist.
func (s *Service) own(ctx context.Context, tenant identity.TenantID, by identity.UserID, id identity.InvitationID) (team.Invitation, error) {
	role, err := s.roleNow(ctx, tenant, by)
	if err != nil {
		return team.Invitation{}, err
	}
	inv, err := s.repo.Invitation(ctx, tenant, id)
	if err == nil && !administers(role) && inv.InvitedBy != by {
		return team.Invitation{}, errx.NotFound("invitation not found")
	}
	return inv, err
}

// Renew implements team.Inviting.
func (s *Service) Renew(ctx context.Context, tenant identity.TenantID, by identity.UserID, id identity.InvitationID) (team.IssuedInvitation, error) {
	var out team.IssuedInvitation
	err := s.alter(ctx, tenant, func(ctx context.Context, _ team.Team) error {
		if _, err := s.inviter(ctx, tenant, by); err != nil {
			return err
		}
		inv, err := s.own(ctx, tenant, by, id)
		if err != nil {
			return err
		}
		if inv.Kind != team.InvitationEmail || !inv.Usable(s.now()) {
			return errx.Conflict("this invitation cannot be sent again: make another")
		}
		again, err := s.recruitment.Reissue(ctx, tenant, inv.ProviderID)
		if err != nil {
			return err
		}
		hold(&inv, again)
		out = issued(inv, again)
		return s.repo.UpdateInvitation(ctx, inv)
	})
	return out, err
}

// Withdraw implements team.Inviting.
func (s *Service) Withdraw(ctx context.Context, tenant identity.TenantID, by identity.UserID, id identity.InvitationID) error {
	return s.alter(ctx, tenant, func(ctx context.Context, _ team.Team) error {
		inv, err := s.own(ctx, tenant, by, id)
		if err != nil {
			return err
		}
		return s.close(ctx, inv, by, team.InvitationRevoked)
	})
}

// close ends an invitation that nobody has used up. The one of the identity
// provider ends when the event arrives, unless a room shares it.
func (s *Service) close(ctx context.Context, inv team.Invitation, by identity.UserID, as team.InvitationState) error {
	if inv.State != team.InvitationOpen && inv.State != team.InvitationProposed {
		return nil
	}
	inv.State = as
	if err := s.repo.UpdateInvitation(ctx, inv); err != nil {
		return err
	}
	return s.events.Publish(ctx, team.NewInvitationRevoked(inv, by, s.now()))
}

// disown ends the links and proposals of someone who goes: a link they keep
// would bring them back.
func (s *Service) disown(ctx context.Context, tenant identity.TenantID, by, user identity.UserID) error {
	return s.closeAll(ctx, tenant, by, func(i team.Invitation) bool {
		return i.InvitedBy == user && (i.Kind == team.InvitationLink || i.State == team.InvitationProposed)
	})
}

// closeAll ends the invitations that are such.
func (s *Service) closeAll(ctx context.Context, tenant identity.TenantID, by identity.UserID, such func(team.Invitation) bool) error {
	pending, err := s.repo.Invitations(ctx, tenant)
	if err != nil {
		return err
	}
	for _, inv := range pending {
		if !such(inv) {
			continue
		}
		if err := s.close(ctx, inv, by, team.InvitationRevoked); err != nil {
			return err
		}
	}
	return nil
}

// Invite implements team.Invitations.
func (s *Service) Invite(ctx context.Context, tenant identity.TenantID, email string, guest bool) (team.Invited, error) {
	if err := s.opened(ctx, tenant); err != nil {
		return team.Invited{}, err
	}
	role := permission.RoleMember
	if guest {
		role = permission.RoleGuest
	}
	got, err := s.recruitment.Recruit(ctx, tenant, email, role)
	if err != nil {
		return team.Invited{}, err
	}
	return got, sameRole(got, role)
}

// Reissue implements team.Invitations.
func (s *Service) Reissue(ctx context.Context, tenant identity.TenantID, id string) (team.Invited, error) {
	if err := s.opened(ctx, tenant); err != nil {
		return team.Invited{}, err
	}
	return s.recruitment.Reissue(ctx, tenant, id)
}

func (s *Service) opened(ctx context.Context, tenant identity.TenantID) error {
	door, err := s.repo.Door(ctx, tenant)
	if err == nil && door.Paused {
		err = team.ErrPaused()
	}
	return err
}

// Revoke implements team.Invitations. One that the team made or shares stays.
func (s *Service) Revoke(ctx context.Context, tenant identity.TenantID, id string) error {
	pending, err := s.repo.Invitations(ctx, tenant)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(pending, func(i team.Invitation) bool { return i.ProviderID == id && i.Usable(s.now()) }) {
		return nil
	}
	return s.recruitment.Revoke(ctx, tenant, id)
}

// AcceptedBy implements team.Invitations.
func (s *Service) AcceptedBy(ctx context.Context, tenant identity.TenantID, id string) (identity.UserID, error) {
	return s.recruitment.AcceptedBy(ctx, tenant, id)
}
