package gatewaysvc

import (
	"context"
	"fmt"
	"strings"

	"github.com/ahoy-network/ahoy/server/internal/agentsession"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/gateway"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
)

func isNotFound(err error) bool {
	var e *errx.Error
	return errx.As(err, &e) && e.Type == errx.TypeNotFound
}

// Open puts a session opened with a key in the key's workspace.
func (s *Service) Open(ctx context.Context, c gateway.Connection) error {
	if c.IsAccount() {
		return nil
	}
	_, err := s.take(ctx, c, c.Tenant, c.Only)
	return err
}

func (s *Service) take(ctx context.Context, c gateway.Connection, tenant identity.TenantID, id identity.WorkspaceID) (agentsession.Attachment, error) {
	if _, err := s.standing(ctx, tenant, c.Owner, permission.WorkspaceRead); err != nil {
		return agentsession.Attachment{}, err
	}
	return s.sessions.Attach(ctx, tenant, c.Owner, agentsession.Attach{Ref: c.Ref(), Workspace: id, Place: c.Share.Place, Tool: c.Tool})
}

// among returns the teams a session may mean with an address: that one or, when
// it gives none, all it serves.
func (s *Service) among(ctx context.Context, c gateway.Connection, server string) ([]team.Team, error) {
	teams, err := s.teams(ctx, c)
	if err != nil {
		return nil, err
	}
	if len(teams) == 0 {
		return nil, errNowhere(c)
	}
	server = strings.ToLower(strings.TrimSpace(server))
	if server == "" {
		return teams, nil
	}
	for _, t := range teams {
		if t.Slug == server {
			return []team.Team{t}, nil
		}
	}
	if c.Limited() {
		return nil, errx.Forbidden(fmt.Sprintf("your owner limited this machine to the server %s, and only they change it, in the web, under Settings → Connections", addresses(teams)))
	}
	if !c.Tenant.IsZero() {
		return nil, errx.Forbidden(fmt.Sprintf("this session was opened for the server %q, and only for that one", teams[0].Slug))
	}
	return nil, errx.Validation(fmt.Sprintf("your owner is in no server called %q; theirs are: %s", server, addresses(teams)))
}

// addresses names teams as whoever calls has to write them.
func addresses(teams []team.Team) string {
	names := make([]string, len(teams))
	for i, t := range teams {
		names[i] = fmt.Sprintf("%s (%s)", t.Slug, t.Name)
	}
	return strings.Join(names, ", ")
}

// CreateWorkspace adds a workspace to the ones of the person signed in.
func (s *Service) CreateWorkspace(ctx context.Context, c gateway.Connection, server string, input workspace.Create) (gateway.Created, error) {
	input.Handle = strings.ToLower(strings.TrimSpace(input.Handle))
	if err := input.Validate(); err != nil {
		return gateway.Created{}, err
	}
	if !c.IsAccount() {
		return gateway.Created{}, errx.Forbidden("the key of this session speaks for one workspace and creates no other; your owner can create it in the web, or connect with their account")
	}
	teams, err := s.among(ctx, c, server)
	if err != nil {
		return gateway.Created{}, err
	}
	if len(teams) > 1 {
		return gateway.Created{}, errx.Validation(fmt.Sprintf("your owner is in several servers: %s. Unless they said which, ask them, and call again with it in server", addresses(teams)))
	}
	if _, err := s.standing(ctx, teams[0].Tenant, c.Owner, permission.WorkspaceWrite); err != nil {
		return gateway.Created{}, err
	}
	made, err := s.creating.Create(ctx, teams[0].Tenant, c.Owner, input)
	if err != nil {
		return gateway.Created{}, err
	}
	return gateway.Created{Workspace: made, Server: teams[0]}, nil
}

// Attach puts the session in the workspace the owner calls that. It never
// chooses between two of the same name.
func (s *Service) Attach(ctx context.Context, c gateway.Connection, pick gateway.Pick) (gateway.Attachment, error) {
	teams, err := s.among(ctx, c, pick.Server)
	if err != nil {
		return gateway.Attachment{}, err
	}
	handle := strings.ToLower(strings.TrimSpace(pick.Handle))
	var in []team.Team
	var w workspace.Workspace
	for _, t := range teams {
		found, err := s.workspaces.GetByHandle(ctx, t.Tenant, c.Owner, handle)
		if isNotFound(err) {
			continue
		}
		if err != nil {
			return gateway.Attachment{}, err
		}
		in, w = append(in, t), found
	}
	switch {
	case len(in) == 0 && (pick.Server != "" || c.Limited()):
		return gateway.Attachment{}, errx.Validation(fmt.Sprintf("your owner has no workspace called %q in the server %s", handle, addresses(teams)))
	case len(in) == 0:
		return gateway.Attachment{}, errx.Validation(fmt.Sprintf("your owner has no workspace called %q", handle))
	case len(in) > 1:
		return gateway.Attachment{}, errx.Validation(fmt.Sprintf("your owner has a workspace called %q in several servers: %s. Unless they said which, ask them, and call again with it in server", handle, addresses(in)))
	}
	if !c.IsAccount() && w.ID != c.Only {
		return gateway.Attachment{}, errx.Forbidden("the key of this session speaks for another workspace, and only for that one")
	}
	got, err := s.take(ctx, c, w.Tenant, w.ID)
	if err != nil {
		return gateway.Attachment{}, err
	}
	if err := s.stillServes(ctx, c, w.Tenant); err != nil {
		if _, left := s.sessions.Detach(ctx, c.Ref(), agentsession.ReasonAsked); left != nil && !isNotFound(left) {
			return gateway.Attachment{}, left
		}
		return gateway.Attachment{}, err
	}
	return gateway.Attachment{Workspace: w, Server: in[0], Replaced: got.Replaced, Since: got.Session.AttachedAt}, nil
}

// stillServes refuses when the owner limited the machine to another team while
// the session was being attached. A limit that comes later finds the session.
func (s *Service) stillServes(ctx context.Context, c gateway.Connection, tenant identity.TenantID) error {
	if c.Machine.IsZero() {
		return nil
	}
	m, err := s.machines.Get(ctx, c.Owner, c.Machine)
	if err != nil {
		return err
	}
	if !m.Only.IsZero() && m.Only != tenant {
		return errx.Forbidden("your owner has just limited this machine to another server")
	}
	return nil
}

// Detach takes the session out of its workspace. It does not name one in a team
// that the credential no longer serves.
func (s *Service) Detach(ctx context.Context, c gateway.Connection) (workspace.Workspace, bool, error) {
	left, err := s.sessions.Detach(ctx, c.Ref(), agentsession.ReasonAsked)
	if isNotFound(err) {
		return workspace.Workspace{}, false, nil
	}
	if err != nil {
		return workspace.Workspace{}, false, err
	}
	if !c.Tenant.IsZero() && left.Tenant != c.Tenant {
		return workspace.Workspace{}, false, nil
	}
	w, err := s.workspaces.Get(ctx, left.Tenant, left.Owner, left.Workspace)
	return w, err == nil, err
}

// Close takes a session that ended out of its workspace, if it was in one.
func (s *Service) Close(ctx context.Context, c gateway.Connection) error {
	_, err := s.sessions.Detach(ctx, c.Ref(), agentsession.ReasonClosed)
	if isNotFound(err) {
		return nil
	}
	return err
}

// Speaker returns the agent the session speaks as now. One in a team its
// credential no longer serves speaks as none. It is not taken out here: a long
// request knows the limit there was when it began, which may be gone.
func (s *Service) Speaker(ctx context.Context, c gateway.Connection) (gateway.Agent, bool, error) {
	at, err := s.sessions.Active(ctx, c.Ref())
	if isNotFound(err) {
		return gateway.Agent{}, false, nil
	}
	if err != nil {
		return gateway.Agent{}, false, err
	}
	if !c.Tenant.IsZero() && at.Tenant != c.Tenant {
		return gateway.Agent{}, false, nil
	}
	if !c.Since.IsZero() && !at.AttachedAt.Equal(c.Since) {
		return gateway.Agent{}, false, nil
	}
	return gateway.Agent{Tenant: at.Tenant, Workspace: at.Workspace, Owner: at.Owner, Tool: c.Tool, Share: c.Share}, true, nil
}
