// Package botpackprograms implements botpack.Programs with the bots and the
// connectors of a team.
package botpackprograms

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/botpack"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
)

// Programs implements botpack.Programs.
type Programs struct {
	bots       workspace.Queries
	connectors notice.Programs
}

var _ botpack.Programs = (*Programs)(nil)

// New builds it.
func New(bots workspace.Queries, connectors notice.Programs) *Programs {
	return &Programs{bots: bots, connectors: connectors}
}

// Get implements botpack.Programs.
func (p *Programs) Get(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.ProgramID) (botpack.Program, error) {
	w, err := p.bots.Get(ctx, tenant, user, identity.WorkspaceOf(id))
	if err == nil && !w.Bot {
		return botpack.Program{}, errx.Business("only a bot has a package")
	}
	var no *errx.Error
	if errx.As(err, &no) && no.Type == errx.TypeNotFound {
		app, err := p.connectors.Administered(ctx, tenant, user, identity.NoticeSourceOf(id))
		if err != nil {
			return botpack.Program{}, err
		}
		return ofSource(app), nil
	}
	if err != nil {
		return botpack.Program{}, err
	}
	return ofWorkspace(w), nil
}

// Look implements botpack.Programs.
func (p *Programs) Look(ctx context.Context, tenant identity.TenantID, ids []identity.ProgramID) (map[identity.ProgramID]botpack.Program, error) {
	out := make(map[identity.ProgramID]botpack.Program, len(ids))
	workspaces := make([]identity.WorkspaceID, len(ids))
	for i, id := range ids {
		out[id] = botpack.Program{ID: id, Tenant: tenant, Handle: id.String(), Gone: true}
		workspaces[i] = identity.WorkspaceOf(id)
	}
	bots, err := p.bots.GetMany(ctx, tenant, workspaces)
	if err != nil {
		return nil, err
	}
	for _, w := range bots {
		out[identity.ProgramOf(w.ID)] = ofWorkspace(w)
	}
	var rest []identity.NoticeSourceID
	for id, x := range out {
		if x.Kind == "" {
			rest = append(rest, identity.NoticeSourceOf(id))
		}
	}
	if len(rest) == 0 {
		return out, nil
	}
	apps, err := p.connectors.Apps(ctx, tenant, rest)
	if err != nil {
		return nil, err
	}
	for _, app := range apps {
		out[identity.ProgramOf(app.ID)] = ofSource(app)
	}
	return out, nil
}

func ofWorkspace(w workspace.Workspace) botpack.Program {
	return botpack.Program{ID: identity.ProgramOf(w.ID), Tenant: w.Tenant, Kind: botpack.KindBot, Name: w.Name, Handle: w.Handle, Owner: w.Owner,
		Away: w.OwnerAway, Gone: w.Deleted() || !w.Bot}
}

func ofSource(s notice.Source) botpack.Program {
	return botpack.Program{ID: identity.ProgramOf(s.ID), Tenant: s.Tenant, Kind: botpack.KindConnector, Name: s.Name, Handle: s.Name, Owner: s.CreatedBy}
}
