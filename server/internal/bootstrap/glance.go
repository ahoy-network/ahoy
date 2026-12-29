package bootstrap

import (
	"context"
	"encoding/base64"

	"github.com/ahoy-network/ahoy/server/internal/auth/adapters/authhttp"
	"github.com/ahoy-network/ahoy/server/internal/contextdoc"
	"github.com/ahoy-network/ahoy/server/internal/draft"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/inbox"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/picture"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/team"
)

// teamLogo shows the logo of a team to someone who is not in it.
func teamLogo(pictures picture.Queries) team.Logo {
	return func(ctx context.Context, tenant identity.TenantID) (string, error) {
		p, err := pictures.Get(ctx, tenant, identity.UserID{}, picture.OfTeam())
		if isNotFound(err) {
			return "", nil
		}
		if err != nil {
			return "", err
		}
		return "data:" + p.ContentType + ";base64," + base64.StdEncoding.EncodeToString(p.Data), nil
	}
}

// glance sums up a team for someone who is looking at another one: what they
// have not read and what waits for their decision.
func glance(messages message.Queries, drafts draft.Queries, inboxes inbox.Queries, contexts contextdoc.Queries, pictures picture.Queries) authhttp.Glancer {
	return func(ctx context.Context, tenant identity.TenantID, user identity.UserID) (authhttp.Glance, error) {
		var out authhttp.Glance
		unread, err := messages.Unread(ctx, tenant, user)
		if err != nil {
			return out, err
		}
		for _, u := range unread {
			out.Pending += u.Messages
		}
		written, err := drafts.List(ctx, tenant, user, query.Pagination{Limit: query.MaxLimit})
		if err != nil {
			return out, err
		}
		for _, d := range written.Items {
			if d.State != draft.StateAsked {
				out.Pending++
			}
		}
		one := query.Pagination{Limit: 1}
		held, err := inboxes.List(ctx, tenant, user, inbox.Filter{State: inbox.StateAwaiting}, one)
		if err != nil {
			return out, err
		}
		proposed, err := contexts.Waiting(ctx, tenant, user, one)
		if err != nil {
			return out, err
		}
		out.Pending += held.Page.Total + proposed.Page.Total
		seen, err := pictures.List(ctx, tenant, user)
		if err != nil {
			return out, err
		}
		for _, p := range seen {
			if p.Subject.Kind == picture.KindTeam {
				out.Logo = p.Version
			}
		}
		return out, nil
	}
}
