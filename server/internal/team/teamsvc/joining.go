package teamsvc

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/team"
)

// again is how long an address waits for another email from the same link.
const again = time.Minute

// open refuses while nobody new gets into a team.
func (s *Service) open(ctx context.Context, tenant identity.TenantID) error {
	door, err := s.repo.Door(ctx, tenant)
	if err == nil && door.Paused {
		return team.ErrPaused()
	}
	return err
}

// link returns the invitation of a token that lets someone in now, and its team.
func (s *Service) link(ctx context.Context, token string) (team.Invitation, team.Team, error) {
	inv, err := s.repo.FindInvitationByToken(ctx, team.HashInvitationToken(token))
	if isNotFound(err) || (err == nil && (inv.Kind != team.InvitationLink || !inv.Usable(s.now()))) {
		return team.Invitation{}, team.Team{}, team.ErrInvalidInvitation()
	}
	if err != nil {
		return team.Invitation{}, team.Team{}, err
	}
	t, err := s.repo.Get(ctx, inv.Tenant)
	if isNotFound(err) {
		err = team.ErrInvalidInvitation()
	}
	return inv, t, err
}

// nameOf is what the identity provider calls someone in the team. An invitation
// is worth showing without it.
func (s *Service) nameOf(ctx context.Context, tenant identity.TenantID, user identity.UserID) string {
	everyone, err := s.Colleagues(ctx, tenant)
	if err != nil {
		return ""
	}
	for _, c := range everyone {
		if c.User == user {
			return c.Name
		}
	}
	return ""
}

// PreviewLink implements team.Joining.
func (s *Service) PreviewLink(ctx context.Context, token string) (team.LinkPreview, error) {
	inv, t, err := s.link(ctx, token)
	if err != nil {
		return team.LinkPreview{}, err
	}
	if err := s.open(ctx, t.Tenant); err != nil {
		return team.LinkPreview{}, err
	}
	sends, err := s.sendsEmail(ctx)
	return team.LinkPreview{Team: t, Inviter: s.nameOf(ctx, t.Tenant, inv.InvitedBy), ExpiresAt: inv.ExpiresAt, SignUp: sends}, err
}

// sendsEmail is whether the identity provider sends email, as it was a minute ago
// at most: anyone who has a link makes Ahoy ask.
func (s *Service) sendsEmail(ctx context.Context) (bool, error) {
	s.mu.Lock()
	known := s.mail
	s.mu.Unlock()
	if s.now().Before(known.until) {
		return known.sends, nil
	}
	sends, err := s.recruitment.SendsEmail(ctx)
	if err != nil {
		return false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mail = mail{sends: sends, until: s.now().Add(standingFor)}
	return sends, nil
}

// usable reads an invitation again under the lock of its team.
func (s *Service) usable(ctx context.Context, inv team.Invitation) (team.Invitation, error) {
	if err := s.open(ctx, inv.Tenant); err != nil {
		return team.Invitation{}, err
	}
	now, err := s.repo.Invitation(ctx, inv.Tenant, inv.ID)
	if err != nil {
		return team.Invitation{}, err
	}
	if !now.Usable(s.now()) {
		return team.Invitation{}, team.ErrInvalidInvitation()
	}
	return now, nil
}

// admit records that visitor is in the team because of an invitation.
func (s *Service) admit(ctx context.Context, t team.Team, visitor team.Visitor, inv team.Invitation) error {
	inv.Uses++
	if err := s.repo.UpdateInvitation(ctx, inv); err != nil {
		return err
	}
	// Later than a departure of this same moment.
	at := s.now().Add(time.Microsecond)
	if err := s.enterTeam(ctx, t, visitor, at, false); err != nil {
		return err
	}
	return s.events.Publish(ctx, team.NewInvitationUsed(inv, visitor.User, at))
}

// enterTeam records an arrival, the first one or another, and does nothing for
// whoever is in the team.
func (s *Service) enterTeam(ctx context.Context, t team.Team, visitor team.Visitor, at time.Time, guest bool) error {
	before, err := s.member(ctx, t.Tenant, visitor.User)
	if err != nil || (!before.JoinedAt.IsZero() && !before.Out()) {
		return err
	}
	joined, err := s.repo.Join(ctx, t.Tenant, visitor.User, at, guest)
	if err != nil || !joined {
		return err
	}
	how := team.NewEntered(t, visitor, at)
	if before.Out() {
		how = team.NewReturned(t.Tenant, visitor.User, at)
	}
	return s.events.Publish(ctx, how, team.NewArrived(t.Tenant, visitor.User, at))
}

// JoinByLink implements team.Joining.
func (s *Service) JoinByLink(ctx context.Context, visitor team.Visitor, token string) (team.Team, error) {
	if err := visitor.Validate(); err != nil {
		return team.Team{}, err
	}
	inv, t, err := s.link(ctx, token)
	if err != nil {
		return team.Team{}, err
	}
	defer s.forget(t.Tenant, visitor.User)
	return t, s.alter(ctx, t.Tenant, func(ctx context.Context, t team.Team) error {
		if in, err := s.Standing(ctx, t.Tenant, visitor.User); err != nil {
			return err
		} else if in.Active {
			return nil
		}
		inv, err := s.usable(ctx, inv)
		if err != nil {
			return err
		}
		if m, err := s.member(ctx, t.Tenant, visitor.User); err != nil {
			return err
		} else if m.Barred {
			return errx.Forbidden("you were taken out of this server: only an invitation to your email brings you back")
		}
		if err := s.admit(ctx, t, visitor, inv); err != nil {
			return err
		}
		return s.recruitment.Enlist(ctx, t.Tenant, visitor.User)
	})
}

// SignUpByLink implements team.Joining. Whoever is invited or in the team gets
// the same answer as anyone else.
func (s *Service) SignUpByLink(ctx context.Context, input team.LinkSignup) error {
	if err := input.Validate(); err != nil {
		return err
	}
	link, t, err := s.link(ctx, input.Token)
	if err != nil {
		return err
	}
	email := team.Address(input.Email)
	// The token must not reach whoever wrote the address, who has not shown that
	// it is theirs: without email there is no way.
	if sends, err := s.sendsEmail(ctx); err != nil {
		return err
	} else if !sends {
		return errx.Business("this Ahoy sends no email, so an account cannot be created from a link: ask to be invited by email instead")
	}
	if !s.mayWrite(t.Tenant, email) {
		return nil
	}
	_, err = s.issuing(ctx, t.Tenant, func(ctx context.Context, invited *team.Invited) (team.IssuedInvitation, error) {
		var none team.IssuedInvitation
		link, err := s.usable(ctx, link)
		if err != nil {
			return none, err
		}
		pending, err := s.repo.Invitations(ctx, t.Tenant)
		if err != nil {
			return none, err
		}
		at := slices.IndexFunc(pending, func(i team.Invitation) bool { return i.Email == email && i.Usable(s.now()) })
		if at >= 0 {
			sent, err := s.recruitment.Reissue(ctx, t.Tenant, pending[at].ProviderID)
			if err != nil {
				return none, err
			}
			hold(&pending[at], sent)
			return none, s.repo.UpdateInvitation(ctx, pending[at])
		}
		if barred, err := s.repo.Barred(ctx, t.Tenant, email); err != nil || barred {
			return none, err
		}
		inv := team.Invitation{
			ID: identity.NewInvitationID(), Tenant: t.Tenant, Kind: team.InvitationEmail, State: team.InvitationOpen, Email: email,
			Role: permission.RoleMember, Rooms: link.Rooms, MaxUses: 1, InvitedBy: link.InvitedBy, CreatedAt: s.now(),
		}
		if err := s.enroll(ctx, &inv, invited); isConflict(err) {
			return none, nil // in the team
		} else if err != nil {
			return none, err
		}
		if invited.Delivery == team.DeliveryPending { // a channel invited them, who knows when
			sent, err := s.recruitment.Reissue(ctx, t.Tenant, inv.ProviderID)
			if err != nil {
				return none, err
			}
			hold(&inv, sent)
		}
		link.Uses++
		if err := s.repo.UpdateInvitation(ctx, link); err != nil {
			return none, err
		}
		if err := s.repo.AddInvitation(ctx, inv); err != nil {
			return none, err
		}
		return none, s.events.Publish(ctx, team.NewInvitationMade(inv))
	})
	return err
}

// mayWrite reports whether an address can get another email because of a link:
// anyone who has it writes any address.
func (s *Service) mayWrite(tenant identity.TenantID, email string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := tenant.String() + " " + email
	if s.now().Before(s.written[key].Add(again)) {
		return false
	}
	if len(s.written) >= maxStandings {
		clear(s.written)
	}
	s.written[key] = s.now()
	return true
}

// Received implements team.Joining.
func (s *Service) Received(ctx context.Context, visitor team.Visitor) ([]team.Received, error) {
	if err := visitor.Validate(); err != nil {
		return nil, err
	}
	waiting, err := s.waiting(ctx, visitor)
	if err != nil {
		return nil, err
	}
	out := []team.Received{}
	for _, inv := range waiting {
		t, err := s.repo.Get(ctx, inv.Tenant)
		if isNotFound(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		m, err := s.member(ctx, inv.Tenant, visitor.User)
		if err != nil {
			return nil, err
		}
		if !m.JoinedAt.IsZero() && !m.Out() {
			continue
		}
		door, err := s.repo.Door(ctx, inv.Tenant)
		if err != nil {
			return nil, err
		}
		if door.Paused {
			continue
		}
		out = append(out, team.Received{ID: inv.ID, Team: t, Inviter: s.nameOf(ctx, inv.Tenant, inv.InvitedBy), ExpiresAt: inv.ExpiresAt})
	}
	return out, nil
}

// waiting returns the usable invitations for an email that visitor has shown to
// be theirs. The identity provider is only asked when there may be some.
func (s *Service) waiting(ctx context.Context, visitor team.Visitor) ([]team.Invitation, error) {
	email := team.Address(visitor.Email)
	if email == "" {
		return nil, nil
	}
	all, err := s.repo.InvitationsFor(ctx, email)
	if err != nil {
		return nil, err
	}
	all = slices.DeleteFunc(all, func(i team.Invitation) bool { return !i.Usable(s.now()) })
	if len(all) == 0 {
		return nil, nil
	}
	if known, err := s.confirmed(ctx, visitor.User); err != nil || known != email {
		return nil, err
	}
	return all, nil
}

// confirmed is the address the identity provider confirmed for someone, as it
// was a minute ago at most.
func (s *Service) confirmed(ctx context.Context, user identity.UserID) (string, error) {
	s.mu.Lock()
	known, ok := s.addresses[user]
	s.mu.Unlock()
	if ok && s.now().Before(known.until) {
		return known.email, nil
	}
	email, err := s.recruitment.Email(ctx, user)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.addresses) >= maxStandings {
		clear(s.addresses)
	}
	s.addresses[user] = address{email: team.Address(email), until: s.now().Add(standingFor)}
	return team.Address(email), nil
}

// Answer implements team.Joining.
func (s *Service) Answer(ctx context.Context, visitor team.Visitor, id identity.InvitationID, accept bool) (team.Team, error) {
	if err := visitor.Validate(); err != nil {
		return team.Team{}, err
	}
	waiting, err := s.waiting(ctx, visitor)
	if err != nil {
		return team.Team{}, err
	}
	at := slices.IndexFunc(waiting, func(i team.Invitation) bool { return i.ID == id })
	if at < 0 {
		return team.Team{}, team.ErrInvalidInvitation()
	}
	tenant := waiting[at].Tenant
	defer s.forget(tenant, visitor.User)
	var out team.Team
	err = s.alter(ctx, tenant, func(ctx context.Context, t team.Team) error {
		out = t
		if !accept {
			now, err := s.repo.Invitation(ctx, tenant, id)
			if err != nil {
				return err
			}
			return s.close(ctx, now, visitor.User, team.InvitationDeclined)
		}
		inv, err := s.usable(ctx, waiting[at])
		if err != nil {
			return err
		}
		if err := s.admit(ctx, t, visitor, inv); err != nil {
			return err
		}
		return s.accept(ctx, inv, visitor.User)
	})
	return out, err
}

// accept uses the invitation of the identity provider, so that the channels that
// share it know who accepted, and it brings back whoever had left.
func (s *Service) accept(ctx context.Context, inv team.Invitation, user identity.UserID) error {
	fresh, err := s.recruitment.Reissue(ctx, inv.Tenant, inv.ProviderID)
	if err != nil {
		return err
	}
	got, err := s.enrollment.Accept(ctx, team.Acceptance{Token: fresh.Token})
	if err != nil {
		return err
	}
	if got.User != user {
		return errors.Join(errx.External("the identity provider gave the invitation to another account"), s.directory.Expel(ctx, inv.Tenant, got.User))
	}
	return nil
}

// Settle implements team.Joining. The identity provider decided whether the
// invitation was accepted in time.
func (s *Service) Settle(ctx context.Context, tenant identity.TenantID, user identity.UserID) error {
	open, err := s.repo.Invitations(ctx, tenant)
	if err != nil {
		return err
	}
	open = slices.DeleteFunc(open, func(i team.Invitation) bool {
		return i.Kind != team.InvitationEmail || i.State != team.InvitationOpen || i.Uses >= i.MaxUses
	})
	if len(open) == 0 {
		return nil
	}
	email, err := s.recruitment.Email(ctx, user)
	if err != nil {
		return err
	}
	for _, inv := range open {
		if inv.Email != team.Address(email) {
			continue
		}
		by, err := s.recruitment.AcceptedBy(ctx, tenant, inv.ProviderID)
		if err != nil {
			return err
		}
		if by != user {
			continue
		}
		if err := s.count(ctx, inv, user); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) count(ctx context.Context, inv team.Invitation, user identity.UserID) error {
	return s.alter(ctx, inv.Tenant, func(ctx context.Context, _ team.Team) error {
		now, err := s.repo.Invitation(ctx, inv.Tenant, inv.ID)
		if err != nil || now.State != team.InvitationOpen || now.Uses >= now.MaxUses {
			return err
		}
		now.Uses++
		if err := s.repo.UpdateInvitation(ctx, now); err != nil {
			return err
		}
		return s.events.Publish(ctx, team.NewInvitationUsed(now, user, s.now()))
	})
}
