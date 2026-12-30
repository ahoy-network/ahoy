// Package botrunkeys implements botrun.Keys: a bot shows a key of its
// workspace, and a connector the one of its source.
package botrunkeys

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/botpack"
	"github.com/ahoy-network/ahoy/server/internal/botrun"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey"
)

const keyName = "Bot runner"

// Keys implements botrun.Keys.
type Keys struct {
	bots       workspacekey.Commands
	connectors notice.Programs
}

var _ botrun.Keys = (*Keys)(nil)

// New builds it.
func New(bots workspacekey.Commands, connectors notice.Programs) *Keys {
	return &Keys{bots: bots, connectors: connectors}
}

// Issue implements botrun.Keys.
func (k *Keys) Issue(ctx context.Context, p botpack.Program, share workspacekey.Share) (identity.WorkspaceKeyID, string, error) {
	if p.Kind == botpack.KindConnector {
		made, err := k.connectors.Rekey(ctx, p.Tenant, identity.NoticeSourceOf(p.ID))
		if err != nil {
			return identity.WorkspaceKeyID{}, "", err
		}
		id, err := notice.KeyOf(made.Source.Hash)
		return id, made.Secret, err
	}
	made, err := k.bots.Create(ctx, p.Tenant, p.Owner, identity.WorkspaceOf(p.ID), workspacekey.Create{Name: keyName, Share: share})
	return made.Key.ID, made.Secret, err
}

// Revoke implements botrun.Keys.
func (k *Keys) Revoke(ctx context.Context, p botpack.Program, id identity.WorkspaceKeyID) error {
	if p.Kind == botpack.KindConnector {
		return k.connectors.Unkey(ctx, p.Tenant, identity.NoticeSourceOf(p.ID), id)
	}
	_, err := k.bots.Revoke(ctx, p.Tenant, p.Owner, identity.WorkspaceOf(p.ID), id)
	return err
}
