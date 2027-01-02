package bootstrap

import (
	"context"
	"encoding/base64"

	"github.com/ahoy-network/ahoy/server/internal/auth/adapters/authhttp"
	"github.com/ahoy-network/ahoy/server/internal/bottool"
	"github.com/ahoy-network/ahoy/server/internal/botturn"
	"github.com/ahoy-network/ahoy/server/internal/contextdoc"
	"github.com/ahoy-network/ahoy/server/internal/draft"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/inbox"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/notice"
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

// pending counts what someone has not read and what waits for their decision.
type pending struct {
	places   team.Places
	messages message.Queries
	drafts   draft.Queries
	inboxes  inbox.Queries
	contexts contextdoc.Queries
	calls    notice.Queries
	tools    bottool.Queries
	turns    botturn.Queries
	inviting team.Inviting
}

func (p pending) in(ctx context.Context, tenant identity.TenantID, user identity.UserID) (int, error) {
	unread, err := p.messages.Unread(ctx, tenant, user)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, u := range unread {
		n += u.Messages + u.Threads
	}
	written, err := p.drafts.List(ctx, tenant, user, query.Pagination{Limit: query.MaxLimit})
	if err != nil {
		return 0, err
	}
	for _, d := range written.Items {
		if d.State != draft.StateAsked {
			n++
		}
	}
	one := query.Pagination{Limit: 1}
	held, err := p.inboxes.List(ctx, tenant, user, inbox.Filter{State: inbox.StateAwaiting}, one)
	if err != nil {
		return 0, err
	}
	proposed, err := p.contexts.Waiting(ctx, tenant, user, one)
	if err != nil {
		return 0, err
	}
	asked, err := p.calls.Asked(ctx, tenant, user)
	if err != nil {
		return 0, err
	}
	wanted, err := p.tools.Asked(ctx, tenant, user)
	if err != nil {
		return 0, err
	}
	hands, err := p.turns.Asked(ctx, tenant, user)
	if err != nil {
		return 0, err
	}
	return n + held.Page.Total + proposed.Page.Total + len(asked) + len(wanted) + len(hands), nil
}

// Pending implements push.Pending: it adds up every team of the person. The people
// proposed for a team are only here: to know who decides may reach iamkit, and a
// page asks for the glance by itself.
func (p pending) Pending(ctx context.Context, user identity.UserID) (int, error) {
	mine, err := p.places.Mine(ctx, user)
	if err != nil {
		return 0, err
	}
	all := 0
	for _, t := range mine {
		n, err := p.in(ctx, t.Tenant, user)
		if err != nil {
			return 0, err
		}
		toDecide, err := p.inviting.ToDecide(ctx, t.Tenant, user)
		if err != nil {
			return 0, err
		}
		all += n + toDecide
	}
	return all, nil
}

// glance sums up a team for someone who is looking at another one.
func glance(waits pending, pictures picture.Queries) authhttp.Glancer {
	return func(ctx context.Context, tenant identity.TenantID, user identity.UserID) (authhttp.Glance, error) {
		var out authhttp.Glance
		var err error
		if out.Pending, err = waits.in(ctx, tenant, user); err != nil {
			return out, err
		}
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
