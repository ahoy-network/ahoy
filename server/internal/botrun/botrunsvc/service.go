// Package botrunsvc implements the ports of botrun.
package botrunsvc

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/botpack"
	"github.com/ahoy-network/ahoy/server/internal/botrun"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/live"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey"
)

const (
	// lookEvery is how often a runner that waits is looked after. There is one
	// for each team, so asking the database costs little and misses nothing.
	lookEvery = time.Second
	// logWithin is how long someone waits for a log.
	logWithin = 15 * time.Second
	keyName   = "Bot runner"
)

// Deps are what the service needs.
type Deps struct {
	Repository botrun.Repository
	Workspaces workspace.Queries
	Packages   botpack.Queries
	Site       botpack.Site // of the pages
	Keys       workspacekey.Commands
	Notices    live.Commands
	Tx         txn.Runner
	Events     event.Publisher
}

// Service orchestrates the use cases.
type Service struct {
	repo       botrun.Repository
	workspaces workspace.Queries
	packages   botpack.Queries
	site       botpack.Site
	keys       workspacekey.Commands
	notices    live.Commands
	tx         txn.Runner
	events     event.Publisher
	logs       *logs
	now        func() time.Time
}

var (
	_ botrun.Commands = (*Service)(nil)
	_ botrun.Queries  = (*Service)(nil)
	_ botrun.Service  = (*Service)(nil)
)

// New builds the service.
func New(d Deps) *Service {
	return &Service{repo: d.Repository, workspaces: d.Workspaces, packages: d.Packages, site: d.Site, keys: d.Keys, notices: d.Notices, tx: d.Tx, events: d.Events,
		logs: newLogs(), now: func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }}
}

func isNotFound(err error) bool {
	var e *errx.Error
	return errx.As(err, &e) && e.Type == errx.TypeNotFound
}

// Ask changes how a bot has to be.
func (s *Service) Ask(ctx context.Context, tenant identity.TenantID, owner identity.UserID, id identity.WorkspaceID, input botrun.Ask) (botrun.Status, error) {
	if err := input.Validate(); err != nil {
		return botrun.Status{}, err
	}
	// NotFound for a bot of someone else, and for one without a package.
	setup, err := s.packages.Get(ctx, tenant, owner, id)
	if err != nil {
		return botrun.Status{}, err
	}
	if input.Action == botrun.ActionOn {
		if missing := setup.Missing(); len(missing) > 0 {
			return botrun.Status{}, errx.Business("the bot needs some settings before it can be turned on").WithDetail("missing", missing)
		}
		runner, err := s.repo.Runner(ctx, tenant)
		if err != nil {
			return botrun.Status{}, err
		}
		if runner.ID.IsZero() {
			return botrun.Status{}, errx.Business("this server has nowhere to run bots yet; an administrator has to connect a machine")
		}
	}
	if err := s.change(ctx, tenant, owner, id, input.Action); err != nil {
		return botrun.Status{}, err
	}
	return s.Get(ctx, tenant, owner, id)
}

func (s *Service) change(ctx context.Context, tenant identity.TenantID, by identity.UserID, id identity.WorkspaceID, a botrun.Action) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		r, err := s.repo.Lock(ctx, tenant, id)
		if err != nil {
			return err
		}
		r, changed, err := r.Do(a, s.now())
		if err != nil || !changed {
			return err
		}
		if err := s.repo.Update(ctx, r); err != nil {
			return err
		}
		return s.events.Publish(ctx, botrun.NewAsked(r, by, a, r.UpdatedAt))
	})
}

// TurnOff turns off a bot of anyone.
func (s *Service) TurnOff(ctx context.Context, tenant identity.TenantID, by identity.UserID, id identity.WorkspaceID) error {
	w, err := s.bot(ctx, tenant, id)
	if err != nil {
		return err
	}
	if err := s.change(ctx, tenant, by, id, botrun.ActionOff); err != nil {
		return err
	}
	return s.tell(ctx, w)
}

// bot is NotFound for anything but a bot that still exists.
func (s *Service) bot(ctx context.Context, tenant identity.TenantID, id identity.WorkspaceID) (workspace.Workspace, error) {
	found, err := s.workspaces.GetMany(ctx, tenant, []identity.WorkspaceID{id})
	if err != nil {
		return workspace.Workspace{}, err
	}
	if len(found) == 0 || !found[0].Bot || found[0].DeletedAt != nil {
		return workspace.Workspace{}, botrun.NotFound()
	}
	return found[0], nil
}

// tell lets the owner of a bot know that something of it changed.
func (s *Service) tell(ctx context.Context, w workspace.Workspace) error {
	return s.notices.Announce(ctx, live.Notice{Tenant: w.Tenant, Topic: live.TopicAgents, Users: []identity.UserID{w.Owner}})
}

// AddRunner replaces the runner of the team.
func (s *Service) AddRunner(ctx context.Context, tenant identity.TenantID, by identity.UserID, input botrun.Add) (botrun.Issued, error) {
	if err := input.Validate(); err != nil {
		return botrun.Issued{}, err
	}
	secret, err := botrun.NewSecret(tenant)
	if err != nil {
		return botrun.Issued{}, err
	}
	r := botrun.Runner{ID: identity.NewBotRunnerID(), Tenant: tenant, By: by, Name: strings.TrimSpace(input.Name),
		Hint: secret[len(secret)-4:], Hash: botrun.HashOf(secret), CreatedAt: s.now()}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.SetRunner(ctx, r); err != nil {
			return err
		}
		return s.events.Publish(ctx, botrun.NewRunnerAdded(r))
	})
	if err != nil {
		return botrun.Issued{}, err
	}
	return botrun.Issued{Runner: r, Secret: secret}, nil
}

// RemoveRunner takes the runner out.
func (s *Service) RemoveRunner(ctx context.Context, tenant identity.TenantID, by identity.UserID) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		r, err := s.repo.Runner(ctx, tenant)
		if err != nil || r.ID.IsZero() {
			return err
		}
		if err := s.repo.DropRunner(ctx, tenant); err != nil {
			return err
		}
		return s.events.Publish(ctx, botrun.NewRunnerRemoved(r, by, s.now()))
	})
}

// Renew deletes the files of a bot and starts it again with another key.
func (s *Service) Renew(ctx context.Context, tenant identity.TenantID, id identity.WorkspaceID, handedOver time.Time) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		r, err := s.repo.Lock(ctx, tenant, id)
		// One that was never turned on has nothing. Doing it twice would delete
		// what the new owner has saved since.
		if err != nil || r.UpdatedAt.IsZero() || !r.HandedOverAt.Before(handedOver) {
			return err
		}
		r.Wipes, r.HandedOverAt, r.UpdatedAt = r.Wipes+1, handedOver, s.now()
		if r.On {
			r.Restarts++
		}
		return s.repo.Update(ctx, r)
	})
}

// Get returns how a bot of owner is.
func (s *Service) Get(ctx context.Context, tenant identity.TenantID, owner identity.UserID, id identity.WorkspaceID) (botrun.Status, error) {
	setup, err := s.packages.Get(ctx, tenant, owner, id)
	if err != nil {
		return botrun.Status{}, err
	}
	r, err := s.repo.Find(ctx, tenant, id)
	if err != nil {
		return botrun.Status{}, err
	}
	runner, err := s.repo.Runner(ctx, tenant)
	if err != nil {
		return botrun.Status{}, err
	}
	_, environments := setup.AtOnce()
	return botrun.Status{Run: r, Runner: runner.State(s.now()), Current: r.Current(setup.Revision), Missing: setup.Missing(), Environments: environments}, nil
}

// All returns the bots that were ever turned on.
func (s *Service) All(ctx context.Context, tenant identity.TenantID) ([]botrun.Listed, error) {
	runs, named, err := s.known(ctx, tenant)
	if err != nil {
		return nil, err
	}
	out := []botrun.Listed{}
	for _, r := range runs {
		if w := named[r.Workspace]; w.DeletedAt == nil {
			out = append(out, botrun.Listed{Run: r, Name: w.Name, Owner: w.Owner})
		}
	}
	return out, nil
}

func (s *Service) known(ctx context.Context, tenant identity.TenantID) ([]botrun.Run, map[identity.WorkspaceID]workspace.Workspace, error) {
	runs, err := s.repo.List(ctx, tenant)
	if err != nil || len(runs) == 0 {
		return nil, nil, err
	}
	ids := make([]identity.WorkspaceID, len(runs))
	for i, r := range runs {
		ids[i] = r.Workspace
	}
	found, err := s.workspaces.GetMany(ctx, tenant, ids)
	if err != nil {
		return nil, nil, err
	}
	named := make(map[identity.WorkspaceID]workspace.Workspace, len(found))
	for _, w := range found {
		named[w.ID] = w
	}
	runs = slices.DeleteFunc(runs, func(r botrun.Run) bool { _, ok := named[r.Workspace]; return !ok })
	return runs, named, nil
}

// Runner returns the runner of the team.
func (s *Service) Runner(ctx context.Context, tenant identity.TenantID) (botrun.Runner, error) {
	return s.repo.Runner(ctx, tenant)
}

// Log asks the runner for the end of a log.
func (s *Service) Log(ctx context.Context, tenant identity.TenantID, owner identity.UserID, id identity.WorkspaceID) (string, error) {
	w, err := s.workspaces.Get(ctx, tenant, owner, id)
	if err != nil {
		return "", err
	}
	if !w.Bot {
		return "", botrun.NotFound()
	}
	runner, err := s.repo.Runner(ctx, tenant)
	if err != nil {
		return "", err
	}
	if runner.State(s.now()) != botrun.RunnerOnline {
		return "", errx.Business("the machine of the bots does not answer")
	}
	ctx, cancel := context.WithTimeout(ctx, logWithin)
	defer cancel()
	text, ok := s.logs.ask(ctx, tenant, id)
	if !ok {
		return "", errx.External("the machine of the bots did not send the log")
	}
	return text, nil
}

// Authenticate returns whose secret it is.
func (s *Service) Authenticate(ctx context.Context, secret string) (botrun.Runner, error) {
	tenant, hash, err := botrun.ParseSecret(secret)
	if err != nil {
		return botrun.Runner{}, err
	}
	r, err := s.repo.Runner(ctx, tenant)
	if err != nil {
		return botrun.Runner{}, err
	}
	if r.ID.IsZero() || subtle.ConstantTimeCompare(r.Hash, hash) != 1 {
		return botrun.Runner{}, botrun.ErrInvalidSecret()
	}
	return r, nil
}

// Work waits until there is something else to make true.
func (s *Service) Work(ctx context.Context, runner botrun.Runner, machine botrun.Machine, mark string, upTo time.Duration) (botrun.Work, error) {
	if err := machine.Validate(); err != nil {
		return botrun.Work{}, err
	}
	if err := s.repo.Seen(ctx, runner.Tenant, runner.ID, machine, s.now()); err != nil {
		return botrun.Work{}, err
	}
	timeUp := time.NewTimer(upTo)
	defer timeUp.Stop()
	look := time.NewTicker(lookEvery)
	defer look.Stop()
	for last := false; ; {
		work, err := s.work(ctx, runner.Tenant, mark)
		if err != nil {
			return work, err
		}
		work.Logs, work.Pages = s.logs.asked(runner.Tenant), s.site.Has()
		if last || work.Mark != mark || len(work.Logs) > 0 {
			return work, nil
		}
		select {
		case <-look.C:
		case <-s.logs.ready(runner.Tenant):
		case <-timeUp.C:
			last = true
		case <-ctx.Done():
			return work, ctx.Err()
		}
	}
}

// work returns what has to be true. When it is what mark names, only the mark.
func (s *Service) work(ctx context.Context, tenant identity.TenantID, mark string) (botrun.Work, error) {
	runs, named, err := s.known(ctx, tenant)
	if err != nil {
		return botrun.Work{}, err
	}
	revisions, err := s.packages.Revisions(ctx, tenant)
	if err != nil {
		return botrun.Work{}, err
	}
	sum := sha256.New()
	bots := make([]botrun.Desired, 0, len(runs))
	for _, r := range runs {
		w := named[r.Workspace]
		revision, packed := revisions[r.Workspace]
		d := botrun.Desired{Workspace: r.Workspace, Handle: w.Handle, On: r.On && packed && !w.OwnerAway, Restarts: r.Restarts, Wipes: r.Wipes, Wiped: r.Report.Wipes,
			Gone: w.DeletedAt != nil, Revision: revision}
		d.On = d.On && !d.Gone
		_, _ = fmt.Fprintln(sum, d.Workspace, d.On, d.Restarts, d.Wipes, d.Gone, d.Revision)
		bots = append(bots, d)
	}
	out := botrun.Work{Mark: hex.EncodeToString(sum.Sum(nil))}
	if out.Mark == mark {
		return out, nil
	}
	for i, d := range bots {
		if !d.On {
			continue
		}
		setup, err := s.packages.Of(ctx, tenant, d.Workspace)
		if isNotFound(err) { // deleted since
			bots[i].On = false
			continue
		}
		if err != nil {
			return botrun.Work{}, err
		}
		bots[i] = s.equip(d, setup)
	}
	out.Bots = bots
	return out, nil
}

// equip adds what a bot runs with. One that lost a setting it needs, such as a
// secret of its former owner, waits turned off until it has it.
func (s *Service) equip(d botrun.Desired, setup botpack.Setup) botrun.Desired {
	if len(setup.Missing()) > 0 {
		d.On = false
		return d
	}
	d.Package, d.Revision = setup.Package, setup.Revision
	d.Env, d.Files = map[string]string{}, map[string]string{}
	for _, x := range setup.Manifest.Settings {
		switch v := setup.Value(x); {
		case x.File != "":
			d.Files[x.File] = v
		case v != "":
			d.Env[x.Env] = v
		}
	}
	d.Conversations, d.Environments = setup.AtOnce()
	d.Places = make([]map[string]string, d.Environments)
	for i := range d.Places {
		d.Places[i] = map[string]string{}
		for _, p := range setup.Manifest.Pages {
			if p.Env != "" && setup.Serves(p) && s.site.Has() {
				d.Places[i][p.Env] = s.site.Address(botpack.PlacePage{Workspace: d.Workspace, Page: p.ID, Place: i + 1})
			}
		}
	}
	d.MemoryMB, d.CPU = setup.Manifest.Size.MemoryMB, setup.Manifest.Size.CPU
	return d
}

// Report takes how a bot is.
func (s *Service) Report(ctx context.Context, runner botrun.Runner, id identity.WorkspaceID, input botrun.Report) error {
	if err := input.Validate(); err != nil {
		return err
	}
	found, err := s.workspaces.GetMany(ctx, runner.Tenant, []identity.WorkspaceID{id})
	if err != nil || len(found) == 0 {
		return err
	}
	w := found[0]
	return s.tx.Do(ctx, func(ctx context.Context) error {
		r, err := s.repo.Lock(ctx, runner.Tenant, id)
		if err != nil || r.UpdatedAt.IsZero() { // never asked for
			return err
		}
		if w.DeletedAt != nil {
			if input.Gone {
				return s.repo.Delete(ctx, runner.Tenant, id)
			}
			return nil
		}
		input = input.Tidy()
		input.Gone, input.At = false, s.now()
		r.Report = input
		if err := s.repo.Update(ctx, r); err != nil {
			return err
		}
		return s.tell(ctx, w)
	})
}

// Key gives an environment that is about to start the key it works with.
func (s *Service) Key(ctx context.Context, runner botrun.Runner, id identity.WorkspaceID, place int) (string, error) {
	w, err := s.bot(ctx, runner.Tenant, id)
	if err != nil {
		return "", err
	}
	setup, err := s.packages.Of(ctx, runner.Tenant, id)
	if err != nil {
		return "", err
	}
	conversations, environments := setup.AtOnce()
	if place < 1 || place > environments {
		return "", errx.Conflict("the bot has no such environment now")
	}
	var share workspacekey.Share
	if environments > 1 { // one alone shares nothing
		share = workspacekey.Share{Place: place, Places: environments, AtOnce: conversations}
	}
	made, err := s.keys.Create(ctx, runner.Tenant, w.Owner, id, workspacekey.Create{Name: keyName, Share: share})
	if err != nil {
		return "", err
	}
	// The keys belong to another domain, so what fails from here on takes the new
	// one back instead of undoing it.
	stale := []identity.WorkspaceKeyID{made.Key.ID}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		r, err := s.repo.Lock(ctx, runner.Tenant, id)
		if err != nil {
			return err
		}
		if !r.On {
			return errx.Conflict("the bot has to be off")
		}
		keys := make([]identity.WorkspaceKeyID, environments)
		former := slices.Clone(r.Keys[copy(keys, r.Keys):])
		former = append(former, keys[place-1])
		keys[place-1] = made.Key.ID
		r.Keys = keys
		if err := s.repo.Update(ctx, r); err != nil {
			return err
		}
		stale = former
		return nil
	})
	for _, key := range stale {
		if key.IsZero() {
			continue
		}
		if _, gone := s.keys.Revoke(ctx, runner.Tenant, w.Owner, id, key); gone != nil && !isNotFound(gone) && err == nil {
			err = gone
		}
	}
	if err != nil {
		return "", err
	}
	return made.Secret, nil
}

// Package returns what a bot is built from.
func (s *Service) Package(ctx context.Context, runner botrun.Runner, id identity.WorkspaceID, pack identity.BotPackageID) (io.ReadCloser, error) {
	content, err := s.packages.Content(ctx, runner.Tenant, id, pack)
	if err != nil {
		return nil, err
	}
	out, in := io.Pipe()
	go func() { _ = in.CloseWithError(botpack.Unpack(content, in)) }()
	return out, nil
}

// PassLog gives a log to whoever waits for it.
func (s *Service) PassLog(_ context.Context, runner botrun.Runner, id identity.WorkspaceID, input botrun.Log) error {
	if err := input.Validate(); err != nil {
		return err
	}
	s.logs.give(runner.Tenant, id, strings.ToValidUTF8(input.Text, "\uFFFD"))
	return nil
}
