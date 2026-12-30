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
	// for each machine, so asking the database costs little and misses nothing.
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
	}
	if err := s.change(ctx, tenant, owner, id, input.Action); err != nil {
		return botrun.Status{}, err
	}
	return s.Get(ctx, tenant, owner, id)
}

func (s *Service) change(ctx context.Context, tenant identity.TenantID, by identity.UserID, id identity.WorkspaceID, a botrun.Action) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		var runners []botrun.Runner
		if a == botrun.ActionOn {
			var err error
			if runners, err = s.repo.LockRunners(ctx, tenant); err != nil {
				return err
			}
		}
		r, err := s.repo.Lock(ctx, tenant, id)
		if err != nil {
			return err
		}
		if a == botrun.ActionOn && r.Runner.IsZero() {
			switch runner, state := botrun.Of(r, runners, s.now()); state {
			case botrun.RunnerNone:
				return errx.Business("this server has nowhere to run bots yet; an administrator has to connect a machine")
			case botrun.RunnerUnchosen:
				return errx.Business("an administrator has to choose the machine of this bot first")
			default:
				r = r.MoveTo(runner.ID, s.now())
			}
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

// Move has a bot run with another runner.
func (s *Service) Move(ctx context.Context, tenant identity.TenantID, by identity.UserID, id identity.WorkspaceID, to identity.BotRunnerID) error {
	w, err := s.bot(ctx, tenant, id)
	if err != nil {
		return err
	}
	if _, err := s.packages.Of(ctx, tenant, id); isNotFound(err) {
		return errx.Business("this bot has no package, so it does not run on the machines of the server")
	} else if err != nil {
		return err
	}
	var former []identity.WorkspaceKeyID
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if _, _, err := s.lockRunner(ctx, tenant, to); err != nil {
			return err
		}
		r, err := s.repo.Lock(ctx, tenant, id)
		if err != nil {
			return err
		}
		if r.Runner == to {
			// Until it has deleted what it may have, no key is of the new one: they
			// are those of a move that could not revoke them.
			if r.Report.Wipes < r.Wipes {
				former = r.Keys
			}
			return nil
		}
		former = r.Keys
		r = r.MoveTo(to, s.now())
		if err := s.repo.Update(ctx, r); err != nil {
			return err
		}
		return s.events.Publish(ctx, botrun.NewMoved(r, by, r.UpdatedAt))
	})
	if err != nil {
		return err
	}
	// The machine it leaves may be off or unreachable, and the bot must not answer
	// from both. The keys stay in the run, so the next ones revoke them too.
	if err := s.revoke(ctx, w, former); err != nil {
		return err
	}
	return s.tell(ctx, w)
}

// lockRunner holds the runners of a team and returns one, and the others.
func (s *Service) lockRunner(ctx context.Context, tenant identity.TenantID, id identity.BotRunnerID) (botrun.Runner, []botrun.Runner, error) {
	all, err := s.repo.LockRunners(ctx, tenant)
	if err != nil {
		return botrun.Runner{}, nil, err
	}
	i := slices.IndexFunc(all, func(r botrun.Runner) bool { return r.ID == id })
	if i < 0 {
		return botrun.Runner{}, nil, botrun.ErrNoRunner()
	}
	return all[i], slices.Delete(slices.Clone(all), i, i+1), nil
}

func free(name string, others []botrun.Runner) error {
	if slices.ContainsFunc(others, func(r botrun.Runner) bool { return strings.EqualFold(r.Name, name) }) {
		return errx.Conflict("another machine has that name").WithDetail("field", "name")
	}
	return nil
}

// sealed returns r with another secret, as one that has not come yet.
func sealed(r botrun.Runner) (botrun.Issued, error) {
	secret, err := botrun.NewSecret(r.Tenant)
	if err != nil {
		return botrun.Issued{}, err
	}
	r.Hint, r.Hash, r.SeenAt, r.Machine = secret[len(secret)-4:], botrun.HashOf(secret), nil, botrun.Machine{}
	return botrun.Issued{Runner: r, Secret: secret}, nil
}

// AddRunner lets a runner in.
func (s *Service) AddRunner(ctx context.Context, tenant identity.TenantID, by identity.UserID, input botrun.Name) (botrun.Issued, error) {
	if err := input.Validate(); err != nil {
		return botrun.Issued{}, err
	}
	made, err := sealed(botrun.Runner{ID: identity.NewBotRunnerID(), Tenant: tenant, By: by, Name: strings.TrimSpace(input.Name), CreatedAt: s.now()})
	if err != nil {
		return botrun.Issued{}, err
	}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		others, err := s.repo.LockRunners(ctx, tenant)
		if err != nil {
			return err
		}
		if err := free(made.Runner.Name, others); err != nil {
			return err
		}
		if err := s.repo.SetRunner(ctx, made.Runner); err != nil {
			return err
		}
		return s.events.Publish(ctx, botrun.NewRunnerAdded(made.Runner))
	})
	if err != nil {
		return botrun.Issued{}, err
	}
	return made, nil
}

// RenameRunner calls a runner something else.
func (s *Service) RenameRunner(ctx context.Context, tenant identity.TenantID, by identity.UserID, id identity.BotRunnerID, input botrun.Name) (botrun.Runner, error) {
	if err := input.Validate(); err != nil {
		return botrun.Runner{}, err
	}
	var out botrun.Runner
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		r, others, err := s.lockRunner(ctx, tenant, id)
		if err != nil {
			return err
		}
		out = r
		if out.Name = strings.TrimSpace(input.Name); out.Name == r.Name {
			return nil
		}
		if err := free(out.Name, others); err != nil {
			return err
		}
		if err := s.repo.SetRunner(ctx, out); err != nil {
			return err
		}
		return s.events.Publish(ctx, botrun.NewRunnerRenamed(out, by, s.now()))
	})
	return out, err
}

// ChangeRunnerKey gives a runner another secret.
func (s *Service) ChangeRunnerKey(ctx context.Context, tenant identity.TenantID, by identity.UserID, id identity.BotRunnerID) (botrun.Issued, error) {
	var made botrun.Issued
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		r, _, err := s.lockRunner(ctx, tenant, id)
		if err != nil {
			return err
		}
		if made, err = sealed(r); err != nil {
			return err
		}
		if err := s.repo.SetRunner(ctx, made.Runner); err != nil {
			return err
		}
		return s.events.Publish(ctx, botrun.NewRunnerKeyChanged(made.Runner, by, s.now()))
	})
	if err != nil {
		return botrun.Issued{}, err
	}
	return made, nil
}

// RemoveRunner takes a runner out. Its bots are turned off and their keys
// revoked first: if that fails, the runner is still there to try again.
func (s *Service) RemoveRunner(ctx context.Context, tenant identity.TenantID, by identity.UserID, id identity.BotRunnerID) error {
	var off []botrun.Run
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		if _, _, err := s.lockRunner(ctx, tenant, id); err != nil {
			return err
		}
		runs, err := s.lockRunsOf(ctx, tenant, id)
		if err != nil {
			return err
		}
		for _, r := range runs {
			if r.Runner != id {
				continue
			}
			r.On, r.UpdatedAt = false, s.now()
			if err := s.repo.Update(ctx, r); err != nil {
				return err
			}
			off = append(off, r)
		}
		return nil
	})
	if isNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	_, named, err := s.known(ctx, tenant)
	if err != nil {
		return err
	}
	for _, r := range off {
		if w, ok := named[r.Workspace]; ok {
			if err := s.revoke(ctx, w, r.Keys); err != nil {
				return err
			}
		}
	}
	err = s.drop(ctx, tenant, by, id, named)
	if isNotFound(err) { // someone else took it out meanwhile
		err = nil
	}
	if err != nil {
		return err
	}
	for _, r := range off {
		if w, ok := named[r.Workspace]; ok {
			if err := s.tell(ctx, w); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Service) drop(ctx context.Context, tenant identity.TenantID, by identity.UserID, id identity.BotRunnerID, named map[identity.WorkspaceID]workspace.Workspace) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		runner, _, err := s.lockRunner(ctx, tenant, id)
		if err != nil {
			return err
		}
		runs, err := s.lockRunsOf(ctx, tenant, id)
		if err != nil {
			return err
		}
		for _, r := range runs {
			if r.On && r.Runner == id {
				return errx.Conflict("a bot of this machine was just turned on; try again")
			}
			r = r.Without(id)
			if w, ok := named[r.Workspace]; ok && w.DeletedAt != nil && r.Nowhere() {
				err = s.repo.Delete(ctx, tenant, r.Workspace)
			} else {
				err = s.repo.Update(ctx, r)
			}
			if err != nil {
				return err
			}
		}
		if err := s.repo.DropRunner(ctx, tenant, id); err != nil {
			return err
		}
		return s.events.Publish(ctx, botrun.NewRunnerRemoved(runner, by, s.now()))
	})
}

// lockRunsOf holds the runs of which a runner has or may have something.
func (s *Service) lockRunsOf(ctx context.Context, tenant identity.TenantID, id identity.BotRunnerID) ([]botrun.Run, error) {
	all, err := s.repo.List(ctx, tenant)
	if err != nil {
		return nil, err
	}
	var out []botrun.Run
	for _, r := range all {
		if r, err = s.repo.Lock(ctx, tenant, r.Workspace); err != nil {
			return nil, err
		}
		if r.Runner == id || slices.Contains(r.Left, id) {
			out = append(out, r)
		}
	}
	return out, nil
}

// Renew deletes the files of a bot and starts it again with another key.
func (s *Service) Renew(ctx context.Context, tenant identity.TenantID, id identity.WorkspaceID, handedOver time.Time) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		r, err := s.repo.Lock(ctx, tenant, id)
		// One without a runner has nothing, and will start without files. Doing it twice would delete
		// what the new owner has saved since.
		if err != nil || r.Runner.IsZero() || !r.HandedOverAt.Before(handedOver) {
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
	runners, err := s.repo.Runners(ctx, tenant)
	if err != nil {
		return botrun.Status{}, err
	}
	_, state := botrun.Of(r, runners, s.now())
	_, environments := setup.AtOnce()
	return botrun.Status{Run: r, Runner: state, Current: r.Current(setup.Revision), Missing: setup.Missing(), Environments: environments}, nil
}

// All returns the bots with a package.
func (s *Service) All(ctx context.Context, tenant identity.TenantID) ([]botrun.Listed, error) {
	runs, err := s.repo.List(ctx, tenant)
	if err != nil {
		return nil, err
	}
	packed, err := s.packages.Revisions(ctx, tenant)
	if err != nil {
		return nil, err
	}
	for _, r := range runs {
		delete(packed, r.Workspace)
	}
	for id := range packed { // never turned on
		runs = append(runs, botrun.Run{Tenant: tenant, Workspace: id})
	}
	slices.SortFunc(runs, func(a, b botrun.Run) int { return strings.Compare(a.Workspace.String(), b.Workspace.String()) })
	runs, named, err := s.name(ctx, tenant, runs)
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
	if err != nil {
		return nil, nil, err
	}
	return s.name(ctx, tenant, runs)
}

// name returns the bots of runs, without those that are not there any more.
func (s *Service) name(ctx context.Context, tenant identity.TenantID, runs []botrun.Run) ([]botrun.Run, map[identity.WorkspaceID]workspace.Workspace, error) {
	if len(runs) == 0 {
		return nil, nil, nil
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

// Runners returns the runners of the team.
func (s *Service) Runners(ctx context.Context, tenant identity.TenantID) ([]botrun.Runner, error) {
	return s.repo.Runners(ctx, tenant)
}

// PlaceOf returns the runner of a bot.
func (s *Service) PlaceOf(ctx context.Context, tenant identity.TenantID, id identity.WorkspaceID) (identity.BotRunnerID, error) {
	r, err := s.repo.Find(ctx, tenant, id)
	return r.Runner, err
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
	r, err := s.repo.Find(ctx, tenant, id)
	if err != nil {
		return "", err
	}
	runners, err := s.repo.Runners(ctx, tenant)
	if err != nil {
		return "", err
	}
	runner, state := botrun.Of(r, runners, s.now())
	if state != botrun.RunnerOnline {
		return "", errx.Business("the machine of the bot does not answer")
	}
	ctx, cancel := context.WithTimeout(ctx, logWithin)
	defer cancel()
	text, ok := s.logs.ask(ctx, runner.ID, id)
	if !ok {
		return "", errx.External("the machine of the bot did not send the log")
	}
	return text, nil
}

// Authenticate returns whose secret it is.
func (s *Service) Authenticate(ctx context.Context, secret string) (botrun.Runner, error) {
	tenant, hash, err := botrun.ParseSecret(secret)
	if err != nil {
		return botrun.Runner{}, err
	}
	runners, err := s.repo.Runners(ctx, tenant)
	if err != nil {
		return botrun.Runner{}, err
	}
	for _, r := range runners {
		if subtle.ConstantTimeCompare(r.Hash, hash) == 1 {
			return r, nil
		}
	}
	return botrun.Runner{}, botrun.ErrInvalidSecret()
}

// still refuses a runner that was taken out, or whose key was changed, while it
// waited.
func (s *Service) still(ctx context.Context, runner botrun.Runner) error {
	runners, err := s.repo.Runners(ctx, runner.Tenant)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(runners, func(r botrun.Runner) bool {
		return r.ID == runner.ID && subtle.ConstantTimeCompare(r.Hash, runner.Hash) == 1
	}) {
		return botrun.ErrInvalidSecret()
	}
	return nil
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
		work, err := s.work(ctx, runner, mark)
		if err != nil {
			return work, err
		}
		work.Logs, work.Pages = s.logs.asked(runner.ID), s.site.Has()
		if last || work.Mark != mark || len(work.Logs) > 0 {
			return work, s.still(ctx, runner)
		}
		select {
		case <-look.C:
		case <-s.logs.ready(runner.ID):
		case <-timeUp.C:
			last = true
		case <-ctx.Done():
			return work, ctx.Err()
		}
	}
}

// work returns what a runner has to make true. When it is what mark names, only
// the mark.
func (s *Service) work(ctx context.Context, runner botrun.Runner, mark string) (botrun.Work, error) {
	tenant := runner.Tenant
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
		here := r.Runner == runner.ID
		if !here && !slices.Contains(r.Left, runner.ID) {
			continue
		}
		w := named[r.Workspace]
		revision, packed := revisions[r.Workspace]
		d := botrun.Desired{Workspace: r.Workspace, Handle: w.Handle, On: r.On && packed && !w.OwnerAway, Restarts: r.Restarts, Wipes: r.Wipes, Wiped: r.Report.Wipes,
			Gone: !here || w.DeletedAt != nil, Revision: revision}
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
		if err != nil || r.UpdatedAt.IsZero() { // of no runner
			return err
		}
		here := r.Runner == runner.ID
		switch deleted := w.DeletedAt != nil; {
		case input.Gone && (deleted || !here):
			if r = r.Without(runner.ID); deleted && r.Nowhere() {
				return s.repo.Delete(ctx, runner.Tenant, id)
			}
			return s.repo.Update(ctx, r)
		case deleted || !here:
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
		if !r.On || r.Runner != runner.ID {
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
	if gone := s.revoke(ctx, w, stale); err == nil {
		err = gone
	}
	if err != nil {
		return "", err
	}
	return made.Secret, nil
}

// revoke stops keys of a bot. Doing it again changes nothing.
func (s *Service) revoke(ctx context.Context, w workspace.Workspace, keys []identity.WorkspaceKeyID) error {
	var failed error
	for _, key := range keys {
		if key.IsZero() {
			continue
		}
		if _, err := s.keys.Revoke(ctx, w.Tenant, w.Owner, w.ID, key); err != nil && !isNotFound(err) && failed == nil {
			failed = err
		}
	}
	return failed
}

// Package returns what a bot is built from.
func (s *Service) Package(ctx context.Context, runner botrun.Runner, id identity.WorkspaceID, pack identity.BotPackageID) (io.ReadCloser, error) {
	r, err := s.repo.Find(ctx, runner.Tenant, id)
	if err != nil {
		return nil, err
	}
	if r.Runner != runner.ID {
		return nil, botrun.NotFound()
	}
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
	s.logs.give(runner.ID, id, strings.ToValidUTF8(input.Text, "\uFFFD"))
	return nil
}
