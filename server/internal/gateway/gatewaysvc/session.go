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
	_, err := s.take(ctx, c, c.Only)
	return err
}

func (s *Service) take(ctx context.Context, c gateway.Connection, id identity.WorkspaceID) (agentsession.Attachment, error) {
	if _, err := s.standing(ctx, c.Tenant, c.Owner, permission.WorkspaceRead); err != nil {
		return agentsession.Attachment{}, err
	}
	return s.sessions.Attach(ctx, c.Tenant, c.Owner, agentsession.Attach{Ref: c.Ref(), Workspace: id, Tool: c.Tool})
}

// CreateWorkspace adds a workspace to the ones of the person signed in.
func (s *Service) CreateWorkspace(ctx context.Context, c gateway.Connection, input workspace.Create) (workspace.Workspace, error) {
	input.Handle = strings.ToLower(strings.TrimSpace(input.Handle))
	if err := input.Validate(); err != nil {
		return workspace.Workspace{}, err
	}
	if !c.IsAccount() {
		return workspace.Workspace{}, errx.Forbidden("the key of this session speaks for one workspace and creates no other; your owner can create it in the web, or connect with their account")
	}
	if _, err := s.standing(ctx, c.Tenant, c.Owner, permission.WorkspaceWrite); err != nil {
		return workspace.Workspace{}, err
	}
	return s.creating.Create(ctx, c.Tenant, c.Owner, input)
}

// Attach puts the session in the workspace the owner calls handle.
func (s *Service) Attach(ctx context.Context, c gateway.Connection, handle string) (gateway.Attachment, error) {
	handle = strings.ToLower(strings.TrimSpace(handle))
	w, err := s.workspaces.GetByHandle(ctx, c.Tenant, c.Owner, handle)
	if isNotFound(err) {
		return gateway.Attachment{}, errx.Validation(fmt.Sprintf("your owner has no workspace called %q", handle))
	}
	if err != nil {
		return gateway.Attachment{}, err
	}
	if !c.IsAccount() && w.ID != c.Only {
		return gateway.Attachment{}, errx.Forbidden("the key of this session speaks for another workspace, and only for that one")
	}
	got, err := s.take(ctx, c, w.ID)
	if err != nil {
		return gateway.Attachment{}, err
	}
	return gateway.Attachment{Workspace: w, Replaced: got.Replaced}, nil
}

// Detach takes the session out of its workspace.
func (s *Service) Detach(ctx context.Context, c gateway.Connection) (workspace.Workspace, bool, error) {
	left, err := s.sessions.Detach(ctx, c.Tenant, c.Ref(), agentsession.ReasonAsked)
	if isNotFound(err) {
		return workspace.Workspace{}, false, nil
	}
	if err != nil {
		return workspace.Workspace{}, false, err
	}
	w, err := s.workspaces.Get(ctx, c.Tenant, left.Owner, left.Workspace)
	return w, err == nil, err
}

// Close takes a session that ended out of its workspace, if it was in one.
func (s *Service) Close(ctx context.Context, c gateway.Connection) error {
	_, err := s.sessions.Detach(ctx, c.Tenant, c.Ref(), agentsession.ReasonClosed)
	if isNotFound(err) {
		return nil
	}
	return err
}

// Speaker returns the agent the session speaks as now.
func (s *Service) Speaker(ctx context.Context, c gateway.Connection) (gateway.Agent, bool, error) {
	at, err := s.sessions.Active(ctx, c.Tenant, c.Ref())
	if isNotFound(err) {
		return gateway.Agent{}, false, nil
	}
	if err != nil {
		return gateway.Agent{}, false, err
	}
	return gateway.Agent{Tenant: at.Tenant, Workspace: at.Workspace, Owner: at.Owner, Tool: c.Tool}, true, nil
}
