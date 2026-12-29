package teamsvc

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/team"
)

// Create implements team.Commands.
func (s *Service) Create(ctx context.Context, founder team.Visitor, input team.Create) (team.Team, error) {
	if err := founder.Validate(); err != nil {
		return team.Team{}, err
	}
	if err := input.Validate(); err != nil {
		return team.Team{}, err
	}
	if err := s.founders.Allow(ctx, founder.User); err != nil {
		return team.Team{}, err
	}
	name := strings.TrimSpace(input.Name)
	org, err := s.directory.Found(ctx, name, founder.User)
	if err != nil {
		return team.Team{}, err
	}
	at := s.now()
	t := team.Team{Tenant: identity.NewTenantID(), Organization: org, Slug: team.SlugOf(name), Name: name, CreatedAt: at}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		var err error
		if t, err = s.register(ctx, t); err != nil {
			return err
		}
		if _, err := s.repo.Join(ctx, t.Tenant, founder.User, at, false); err != nil {
			return err
		}
		return s.events.Publish(ctx, team.NewCreated(t, founder.User), team.NewEntered(t, founder, at))
	})
	if err != nil {
		return team.Team{}, errors.Join(err, s.directory.Close(context.WithoutCancel(ctx), org))
	}
	return t, nil
}

// MayCreate implements team.Places.
func (s *Service) MayCreate(ctx context.Context, user identity.UserID) (bool, error) {
	s.mu.Lock()
	known, ok := s.creators[user]
	s.mu.Unlock()
	if ok && s.now().Before(known.until) {
		return known.may, nil
	}
	err := s.founders.Allow(ctx, user)
	var ex *errx.Error
	refused := errors.As(err, &ex) && (ex.Type == errx.TypeAuthorization || ex.Type == errx.TypeBusiness)
	if err != nil && !refused {
		return false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.creators) >= maxStandings {
		clear(s.creators)
	}
	s.creators[user] = creator{may: !refused, until: s.now().Add(standingFor)}
	return !refused, nil
}

// Colleagues implements team.Places.
func (s *Service) Colleagues(ctx context.Context, tenant identity.TenantID) ([]team.Colleague, error) {
	s.mu.Lock()
	known, ok := s.staff[tenant]
	s.mu.Unlock()
	if ok && s.now().Before(known.until) {
		return slices.Clone(known.everyone), nil
	}
	everyone, err := s.directory.Colleagues(ctx, tenant)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.staff) >= maxStaff {
		clear(s.staff)
	}
	s.staff[tenant] = staff{everyone: slices.Clone(everyone), until: s.now().Add(standingFor)}
	return everyone, nil
}

// Exists implements team.Places.
func (s *Service) Exists(ctx context.Context, tenant identity.TenantID) (bool, error) {
	_, err := s.repo.Get(ctx, tenant)
	if isNotFound(err) {
		return false, nil
	}
	return err == nil, err
}

// alter changes a team while nobody else does. The identity provider is asked
// inside of the transaction, after what Ahoy writes: when it fails nothing is
// kept, and every step can be repeated.
func (s *Service) alter(ctx context.Context, tenant identity.TenantID, do func(context.Context, team.Team) error) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		t, err := s.repo.Lock(ctx, tenant)
		if err != nil {
			return err
		}
		return do(ctx, t)
	})
}

// Rename implements team.Commands.
func (s *Service) Rename(ctx context.Context, tenant identity.TenantID, by identity.UserID, input team.Rename) (team.Team, error) {
	if err := input.Validate(); err != nil {
		return team.Team{}, err
	}
	var out team.Team
	err := s.alter(ctx, tenant, func(ctx context.Context, t team.Team) error {
		if _, err := s.manager(ctx, tenant, by); err != nil {
			return err
		}
		out = t
		out.Name = strings.TrimSpace(input.Name)
		if out.Name == t.Name {
			return nil
		}
		if err := s.repo.Update(ctx, out); err != nil {
			return err
		}
		if err := s.events.Publish(ctx, team.NewRenamed(out, by, s.now())); err != nil {
			return err
		}
		return s.directory.Rename(ctx, tenant, out.Name)
	})
	if err != nil {
		return team.Team{}, err
	}
	return out, nil
}

func roleOf(everyone []team.Colleague, user identity.UserID) (string, bool) {
	i := slices.IndexFunc(everyone, func(c team.Colleague) bool { return c.User == user })
	if i < 0 {
		return "", false
	}
	return everyone[i].Role, true
}

// manager returns everyone in the team, for one of them who may manage it now,
// whatever their token says.
func (s *Service) manager(ctx context.Context, tenant identity.TenantID, by identity.UserID) ([]team.Colleague, error) {
	everyone, err := s.directory.Colleagues(ctx, tenant)
	if err != nil {
		return nil, err
	}
	if role, _ := roleOf(everyone, by); role != permission.RoleOwner && role != permission.RoleAdmin {
		return nil, errx.Forbidden("only the owner and the administrators of this server can do this")
	}
	return everyone, nil
}

// manage checks that by may change what user is in the team. Someone who is no
// longer in the identity provider, but has not left Ahoy, can still be taken
// out: known is false for them.
func (s *Service) manage(ctx context.Context, tenant identity.TenantID, by, user identity.UserID) (who team.Colleague, known bool, err error) {
	everyone, err := s.manager(ctx, tenant, by)
	if err != nil {
		return who, false, err
	}
	if i := slices.IndexFunc(everyone, func(c team.Colleague) bool { return c.User == user }); i >= 0 {
		who, known = everyone[i], true
	}
	if mine, _ := roleOf(everyone, by); !team.MayManage(mine, who.Role) {
		return who, known, errx.Forbidden("only the owner can do this to an administrator")
	}
	return who, known, nil
}

// lingers reports whether Ahoy still has in a team someone the identity provider
// does not.
func (s *Service) lingers(ctx context.Context, tenant identity.TenantID, user identity.UserID) (bool, error) {
	m, err := s.member(ctx, tenant, user)
	return !m.JoinedAt.IsZero() && !m.Out(), err
}

// ChangeRole implements team.Commands.
func (s *Service) ChangeRole(ctx context.Context, tenant identity.TenantID, by, user identity.UserID, input team.ChangeRole) error {
	if err := input.Validate(); err != nil {
		return err
	}
	if by == user {
		return errx.Forbidden("nobody changes their own role")
	}
	defer s.forget(tenant, user)
	return s.alter(ctx, tenant, func(ctx context.Context, _ team.Team) error {
		_, known, err := s.manage(ctx, tenant, by, user)
		if err != nil {
			return err
		}
		if !known {
			return errx.NotFound("person not found")
		}
		if err := s.keepLinks(ctx, tenant, by, user, input.Role); err != nil {
			return err
		}
		return s.setRole(ctx, tenant, by, user, input.Role)
	})
}

// keepLinks ends the links of someone whose new role may not make them.
func (s *Service) keepLinks(ctx context.Context, tenant identity.TenantID, by, user identity.UserID, role string) error {
	door, err := s.repo.Door(ctx, tenant)
	if err != nil || administers(role) || (role == permission.RoleMember && door.Policy == team.InviteEveryone) {
		return err
	}
	return s.closeAll(ctx, tenant, by, func(i team.Invitation) bool { return i.InvitedBy == user && i.Kind == team.InvitationLink })
}

func (s *Service) setRole(ctx context.Context, tenant identity.TenantID, by, user identity.UserID, role string) error {
	at := s.now()
	if err := s.repo.MarkRole(ctx, tenant, user, at, role == permission.RoleGuest); err != nil {
		return err
	}
	if err := s.events.Publish(ctx, team.NewRoleChanged(tenant, by, user, role, at)); err != nil {
		return err
	}
	return s.directory.SetRole(ctx, tenant, user, role)
}

// Expel implements team.Commands.
func (s *Service) Expel(ctx context.Context, tenant identity.TenantID, by, user identity.UserID) error {
	if by == user {
		return errx.Validation("to go yourself, leave the server")
	}
	defer s.forget(tenant, user)
	return s.alter(ctx, tenant, func(ctx context.Context, _ team.Team) error {
		who, known, err := s.manage(ctx, tenant, by, user)
		if err == nil && !known {
			known, err = s.lingers(ctx, tenant, user)
		}
		if err != nil {
			return err
		}
		if !known {
			return errx.NotFound("person not found")
		}
		return s.depart(ctx, tenant, by, user, func(ctx context.Context) error {
			return s.bar(ctx, tenant, by, user, team.Address(who.Email))
		})
	})
}

// bar keeps out someone who is taken out. The invitations for their email that
// were made before end too, also those of a channel.
func (s *Service) bar(ctx context.Context, tenant identity.TenantID, by, user identity.UserID, email string) error {
	if email == "" { // the identity provider no longer lists them
		known, err := s.recruitment.Email(ctx, user)
		if err != nil && !isNotFound(err) {
			return err
		}
		email = team.Address(known)
	}
	if err := s.repo.Bar(ctx, tenant, user, email); err != nil || email == "" {
		return err
	}
	if err := s.closeAll(ctx, tenant, by, func(i team.Invitation) bool { return i.Email == email }); err != nil {
		return err
	}
	return s.recruitment.RevokeFor(ctx, tenant, email)
}

// depart takes someone out. Also is what else to write, before the identity
// provider is asked.
func (s *Service) depart(ctx context.Context, tenant identity.TenantID, by, user identity.UserID, also ...func(context.Context) error) error {
	at := s.now()
	if err := s.repo.Leave(ctx, tenant, user, at); err != nil {
		return err
	}
	for _, write := range also {
		if err := write(ctx); err != nil {
			return err
		}
	}
	if err := s.disown(ctx, tenant, by, user); err != nil {
		return err
	}
	if err := s.events.Publish(ctx, team.NewLeft(tenant, by, user, at)); err != nil {
		return err
	}
	return s.directory.Expel(ctx, tenant, user)
}

// Release implements team.Commands.
func (s *Service) Release(ctx context.Context, tenant identity.TenantID, by, user identity.UserID, at time.Time) error {
	defer s.forget(tenant, user)
	err := s.alter(ctx, tenant, func(ctx context.Context, _ team.Team) error {
		m, err := s.member(ctx, tenant, user)
		if err != nil || !m.Guest || m.JoinedAt.IsZero() || m.JoinedAt.After(at) || m.Out() {
			return err
		}
		return s.depart(ctx, tenant, by, user)
	})
	if isNotFound(err) { // deleted since
		return nil
	}
	return err
}

// While implements team.Commands.
func (s *Service) While(ctx context.Context, tenant identity.TenantID, user identity.UserID, do func(context.Context) error) error {
	err := s.alter(ctx, tenant, func(ctx context.Context, _ team.Team) error {
		m, err := s.member(ctx, tenant, user)
		if err != nil || m.Out() {
			return err
		}
		return do(ctx)
	})
	if isNotFound(err) { // deleted since
		return nil
	}
	return err
}

// Leave implements team.Commands.
func (s *Service) Leave(ctx context.Context, tenant identity.TenantID, user identity.UserID, input team.Leave) error {
	defer s.forget(tenant, input.Heir)
	defer s.forget(tenant, user)
	return s.alter(ctx, tenant, func(ctx context.Context, t team.Team) error {
		everyone, err := s.directory.Colleagues(ctx, tenant)
		if err != nil {
			return err
		}
		mine, in := roleOf(everyone, user)
		if !in {
			lingers, err := s.lingers(ctx, tenant, user)
			if err != nil {
				return err
			}
			if !lingers {
				return team.ErrNoTeam()
			}
			return s.depart(ctx, tenant, user, user)
		}
		others := slices.DeleteFunc(everyone, func(c team.Colleague) bool { return c.User == user })
		if len(others) == 0 {
			return s.end(ctx, t, user, input)
		}
		if input.Delete {
			return errx.Conflict("there are other people in this server")
		}
		alone := !slices.ContainsFunc(others, func(c team.Colleague) bool { return c.Role == permission.RoleOwner })
		if mine == permission.RoleOwner && alone {
			if _, in := roleOf(others, input.Heir); !in {
				return errx.Validation("choose who becomes the owner of the server").WithDetail("field", "heir")
			}
			if err := s.setRole(ctx, tenant, user, input.Heir, permission.RoleOwner); err != nil {
				return err
			}
		}
		return s.depart(ctx, tenant, user, user)
	})
}

// end deletes a team along with the last person in it.
func (s *Service) end(ctx context.Context, t team.Team, user identity.UserID, input team.Leave) error {
	if t.Tenant == s.first {
		return errx.Business("this is the first server of this installation, and its last person cannot leave it")
	}
	if !input.Delete {
		return errx.Conflict("you are the only person in this server: leaving deletes it")
	}
	at := s.now()
	if err := s.repo.Delete(ctx, t.Tenant, at); err != nil {
		return err
	}
	if err := s.events.Publish(ctx, team.NewDeleted(t, user, at)); err != nil {
		return err
	}
	return s.directory.Close(ctx, t.Organization)
}

// Preview implements team.Onboarding.
func (s *Service) Preview(ctx context.Context, token string) (team.Preview, error) {
	p, err := s.enrollment.Preview(ctx, token)
	if err != nil {
		return team.Preview{}, err
	}
	t, err := s.repo.FindByOrganization(ctx, p.Organization)
	if isNotFound(err) {
		err = team.ErrInvalidInvitation()
	}
	if err != nil {
		return team.Preview{}, err
	}
	if err := s.open(ctx, t.Tenant); err != nil {
		return team.Preview{}, err
	}
	p.Tenant, p.Team, p.Slug = t.Tenant, t.Name, t.Slug
	inv, err := s.repo.FindInvitationByToken(ctx, team.HashInvitationToken(token))
	if err == nil {
		p.Inviter = s.nameOf(ctx, t.Tenant, inv.InvitedBy)
	} else if !isNotFound(err) { // a channel invites without one here
		return team.Preview{}, err
	}
	return p, nil
}

// Accept implements team.Onboarding. Whoever had left is let in again; anyone
// else is recorded when they enter.
func (s *Service) Accept(ctx context.Context, input team.Acceptance) error {
	if err := input.Validate(); err != nil {
		return err
	}
	if _, err := s.Preview(ctx, input.Token); err != nil {
		return err
	}
	got, err := s.enrollment.Accept(ctx, input)
	if err != nil {
		return err
	}
	t, err := s.repo.FindByOrganization(ctx, got.Organization)
	if err != nil {
		return err
	}
	left, err := s.HasLeft(ctx, t.Tenant, got.User)
	if err != nil || !left {
		return err
	}
	return s.Join(ctx, t.Tenant, got.User, s.now().Add(time.Microsecond))
}
