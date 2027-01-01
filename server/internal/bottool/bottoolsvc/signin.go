package bottoolsvc

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/bottool"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// signsIn asks a tool how people sign in to it, and where.
func (s *Service) signsIn(ctx context.Context, o bottool.Offer) (bottool.SignIn, string, error) {
	if !o.TakesSignIn() {
		return bottool.SignInNone, "", nil
	}
	r, err := s.doors.Find(ctx, o.Address)
	switch {
	case errors.Is(err, bottool.ErrNoSignIn):
		return bottool.SignInNone, "", nil
	case err != nil:
		return bottool.SignInNone, "", err
	case r.Register == "":
		return bottool.SignInApp, r.Host(), nil
	}
	return bottool.SignInOpen, r.Host(), nil
}

// Preview reads a server.json, and looks for where people sign in. One that this
// server does not reach may still be good for a bot, which is somewhere else.
func (s *Service) Preview(ctx context.Context, raw string) (bottool.Tool, error) {
	o, err := bottool.Read(raw)
	if err != nil {
		return bottool.Tool{}, err
	}
	t := bottool.Tool{Offer: o}
	t.SignIn, t.SignInAt, _ = s.signsIn(ctx, o)
	return t, nil
}

func (s *Service) realm(ctx context.Context, t bottool.Tool) (bottool.Realm, error) {
	r, err := s.doors.Find(ctx, t.Address)
	switch {
	case errors.Is(err, bottool.ErrNoSignIn):
		return r, errx.Business(t.Title + " has no sign-in that Ahoy can use")
	case err != nil:
		return r, away(t, err)
	case !t.Reviewed && r.Host() != t.SignInAt:
		// People were told where they sign in.
		return r, errx.Business(t.Title + " signs people in somewhere else now; an administrator has to remove it from the server and add it again")
	}
	return r, nil
}

func away(t bottool.Tool, err error) error {
	return errx.Wrap(err, t.Title+" does not answer; try again in a while", errx.TypeExternal)
}

func (s *Service) tool(ctx context.Context, tenant identity.TenantID, id identity.BotToolID) (bottool.Tool, error) {
	all, err := s.repo.Tools(ctx, tenant)
	if err != nil {
		return bottool.Tool{}, err
	}
	i := slices.IndexFunc(all, func(t bottool.Tool) bool { return t.ID == id })
	if i < 0 {
		return bottool.Tool{}, bottool.NotFound()
	}
	return all[i], nil
}

// Register keeps the app that an administrator registered in a service.
func (s *Service) Register(ctx context.Context, tenant identity.TenantID, by identity.UserID, id identity.BotToolID, app bottool.App) error {
	if err := app.Validate(); err != nil {
		return err
	}
	t, err := s.tool(ctx, tenant, id)
	if err != nil {
		return err
	}
	if t.SignIn != bottool.SignInApp {
		return errx.Business(t.Title + " needs no app of yours")
	}
	r, err := s.realm(ctx, t)
	if err != nil {
		return err
	}
	// Its secret goes to that one and to no other.
	app.Issuer, app.Method = r.Issuer, ""
	return s.tx.Do(ctx, func(ctx context.Context) error {
		if t, err = s.held(ctx, tenant, id); err != nil {
			return err
		}
		if err := s.repo.UpdateApp(ctx, tenant, id, app); err != nil {
			return err
		}
		return s.events.Publish(ctx, bottool.NewRegistered(t, by, s.now()))
	})
}

// SignIn begins to let a bot in with the account of its owner.
func (s *Service) SignIn(ctx context.Context, tenant identity.TenantID, owner identity.UserID, bot identity.WorkspaceID, id identity.BotToolID, mode bottool.Mode) (bottool.Attempt, string, error) {
	none := func(err error) (bottool.Attempt, string, error) { return bottool.Attempt{}, "", err }
	if mode != "" {
		if err := mode.Validate(); err != nil {
			return none(err)
		}
	}
	if err := s.mine(ctx, tenant, owner, bot); err != nil {
		return none(err)
	}
	t, err := s.tool(ctx, tenant, id)
	if err != nil {
		return none(err)
	}
	switch {
	case t.SignIn == bottool.SignInNone:
		return none(errx.Business(t.Title + " has no sign-in that Ahoy can use"))
	case !t.SignsIn():
		return none(errx.Business("an administrator has to set up the sign-in of " + t.Title + " first, in the settings of the server"))
	}
	r, err := s.realm(ctx, t)
	if err != nil {
		return none(err)
	}
	var app bottool.App
	switch {
	case t.SignIn == bottool.SignInApp && t.App.Issuer != r.Issuer:
		return none(errx.Business(t.Title + " signs people in somewhere else now; an administrator has to set up its sign-in again"))
	case t.SignIn == bottool.SignInApp:
		app = *t.App
	case r.Register == "":
		return none(errx.Business(t.Title + " no longer lets Ahoy in by itself; an administrator has to remove it from the server and add it again"))
	default:
		if app, err = s.doors.Introduce(ctx, r, s.redirect); err != nil {
			return none(away(t, err))
		}
	}
	a, page, err := bottool.Begin(r, app, s.redirect, s.now())
	if err != nil {
		return none(err)
	}
	a.Tenant, a.User, a.Bot, a.Tool, a.Mode = tenant, owner, bot, id, mode
	return a, page, nil
}

// Finish gives the bot the access that the browser came back with.
func (s *Service) Finish(ctx context.Context, a bottool.Attempt, back bottool.Return) error {
	if err := a.Check(back, s.now()); err != nil {
		return err
	}
	g, err := s.doors.Enter(ctx, a, back.Code, s.redirect)
	if errors.Is(err, bottool.ErrOver) {
		return errx.Business("the service did not take the sign-in")
	}
	if err != nil {
		return errx.Wrap(err, "the service does not answer", errx.TypeExternal)
	}
	return s.tx.Do(ctx, func(ctx context.Context) error {
		t, err := s.held(ctx, a.Tenant, a.Tool)
		if err != nil {
			return err
		}
		// Under the lock, as in Connect.
		if err := s.mine(ctx, a.Tenant, a.User, a.Bot); err != nil {
			return err
		}
		have, err := s.repo.Connections(ctx, a.Tenant, a.Bot)
		if err != nil {
			return err
		}
		c, err := place(have, a.Tenant, a.Bot, a.Tool)
		if err != nil {
			return err
		}
		was := c.Rules.Mode
		c = c.Enter(t.Offer, a.User, g, a.Mode, s.now())
		if err := s.repo.Update(ctx, c); err != nil {
			return err
		}
		if c.Rules.Mode != was {
			if err := s.ruled(ctx, t, c, a.User); err != nil {
				return err
			}
		}
		return s.events.Publish(ctx, bottool.NewConnected(t, a.Bot, a.User, c.UpdatedAt))
	})
}

const (
	// renewPatience is how long a bot waits for a renewal, which goes on without it.
	renewPatience = 8 * time.Second
	renewSaves    = 3 // how many times keeping one is tried
)

type renewal struct {
	now   bottool.Connection
	ended bool
	err   error
}

// renew renews what is about to end among have, and says whether something had
// ended for good. What cannot be renewed now is tried again later.
func (s *Service) renew(ctx context.Context, have map[identity.BotToolID]bottool.Connection) (bool, error) {
	due := 0
	done := make(chan renewal, len(have))
	for _, c := range have {
		if !c.Grant.Due(s.now()) {
			continue
		}
		due++
		// Once a service has taken a renewal the former one is worth nothing, so
		// neither a bot that hangs up nor a slow answer may cut this short.
		go func() { done <- s.renewed(context.WithoutCancel(ctx), c) }()
	}
	ended := false
	patience := time.NewTimer(renewPatience)
	defer patience.Stop()
	for range due {
		select {
		case r := <-done:
			if r.err != nil {
				return ended, r.err
			}
			have[r.now.Tool], ended = r.now, ended || r.ended
		case <-patience.C:
			return ended, nil // it goes on with what it had, and asks again
		case <-ctx.Done():
			return ended, ctx.Err()
		}
	}
	return ended, nil
}

func (s *Service) renewed(ctx context.Context, c bottool.Connection) renewal {
	// Many services take each renewal once, so one replica claims it first.
	mine := false
	now, err := s.alter(ctx, c, func(now *bottool.Connection) bool {
		if mine = now.Grant.Due(s.now()); mine {
			g := now.Grant.Claimed(s.now())
			now.Grant = &g
		}
		return mine
	})
	if err != nil || !mine {
		return renewal{now: now, err: err}
	}
	next, err := s.doors.Renew(ctx, *now.Grant)
	over := errors.Is(err, bottool.ErrOver)
	if err != nil && !over {
		return renewal{now: now}
	}
	for try := 1; ; try++ {
		kept, err := s.alter(ctx, now, func(c *bottool.Connection) bool {
			g := next
			if over {
				g = *c.Grant
				g.Refresh, g.RenewAt = "", time.Time{}
				c.State = bottool.StateDenied
			} else {
				g.Doubted = c.Grant.Doubted
			}
			c.Grant = &g
			return true
		})
		if err == nil || try == renewSaves {
			return renewal{now: kept, ended: over, err: err}
		}
		time.Sleep(time.Duration(try) * 200 * time.Millisecond)
	}
}

// alter changes a connection under the lock, unless its access is another one by
// then, and returns it as it is.
func (s *Service) alter(ctx context.Context, c bottool.Connection, change func(*bottool.Connection) bool) (bottool.Connection, error) {
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.Lock(ctx, c.Tenant); err != nil {
			return err
		}
		have, err := s.repo.Connections(ctx, c.Tenant, c.Bot)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(have, func(x bottool.Connection) bool { return x.Tool == c.Tool })
		if i < 0 {
			return nil // the bot is told the next time it asks
		}
		same := have[i].Grant != nil && have[i].UpdatedAt.Equal(c.UpdatedAt) && have[i].Grant.At.Equal(c.Grant.At)
		c = have[i]
		if !same || !change(&c) {
			return nil
		}
		return s.repo.Update(ctx, c)
	})
	return c, err
}
