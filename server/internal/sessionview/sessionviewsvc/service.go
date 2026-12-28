// Package sessionviewsvc implements the sessionview ports over the connections
// of this replica.
package sessionviewsvc

import (
	"context"
	"sync"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/sessionview"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
)

type agent struct {
	tenant    identity.TenantID
	workspace identity.WorkspaceID
}

// meeting is who looks at the session of an agent, and who waits to show it.
type meeting struct {
	view      identity.SessionViewID // zero when nobody looks
	viewers   map[*viewing]struct{}
	attending map[*attending]struct{}
}

// Service keeps who is looking at what.
type Service struct {
	workspaces workspace.Queries

	mu       sync.Mutex
	meetings map[agent]*meeting
	stopped  bool
}

var (
	_ sessionview.Commands = (*Service)(nil)
	_ sessionview.Queries  = (*Service)(nil)
)

// New builds the service.
func New(workspaces workspace.Queries) *Service {
	return &Service{workspaces: workspaces, meetings: map[agent]*meeting{}}
}

// allowed refuses unless the agent is the owner's and shows its session.
func (s *Service) allowed(ctx context.Context, tenant identity.TenantID, owner identity.UserID, id identity.WorkspaceID) error {
	w, err := s.workspaces.Get(ctx, tenant, owner, id)
	if err != nil {
		return err
	}
	if !w.ShowSession {
		return errx.Conflict("this agent does not show its session")
	}
	return nil
}

// Show passes an update to everyone looking.
func (s *Service) Show(ctx context.Context, tenant identity.TenantID, owner identity.UserID, id identity.WorkspaceID, u sessionview.Update) error {
	if err := u.Validate(); err != nil {
		return err
	}
	err := s.allowed(ctx, tenant, owner, id)
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.meetings[agent{tenant, id}]
	if err != nil {
		var e *errx.Error
		if m != nil && errx.As(err, &e) && e.Type == errx.TypeConflict { // turned off meanwhile
			for v := range m.viewers {
				v.end()
			}
		}
		return err
	}
	if m == nil || m.view != u.View {
		return errx.Conflict("nobody is looking at this view any more")
	}
	for v := range m.viewers {
		v.add(u)
	}
	return nil
}

// Look starts a view of the session of one of the owner's agents.
func (s *Service) Look(ctx context.Context, tenant identity.TenantID, owner identity.UserID, id identity.WorkspaceID, entries int) (sessionview.Viewing, error) {
	if err := s.allowed(ctx, tenant, owner, id); err != nil {
		return nil, err
	}
	if entries <= 0 {
		entries = sessionview.DefaultEntries
	}
	at := agent{tenant, id}
	v := &viewing{entries: min(entries, sessionview.MaxEntries), ready: make(chan struct{}, 1), done: make(chan struct{})}
	v.close = func() { s.leave(at, v) }
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		v.end()
		return v, nil
	}
	m := s.meet(at)
	m.viewers[v] = struct{}{}
	// The newcomer lacks what the others were sent, so all start again.
	m.view = identity.NewSessionViewID()
	m.tell()
	return v, nil
}

// Attend tells what is wanted of an agent's session as it changes.
func (s *Service) Attend(tenant identity.TenantID, id identity.WorkspaceID) sessionview.Attending {
	at := agent{tenant, id}
	a := &attending{changed: make(chan struct{}, 1)}
	a.wanted = func() sessionview.Wanted {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.meetings[at].wanted()
	}
	a.close = func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if m := s.meetings[at]; m != nil {
			delete(m.attending, a)
			s.forget(at, m)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.meet(at).attending[a] = struct{}{}
	return a
}

// Stop ends every view, present and future.
func (s *Service) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopped = true
	for _, m := range s.meetings {
		for v := range m.viewers {
			v.end()
		}
	}
}

func (s *Service) leave(at agent, v *viewing) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.meetings[at]
	if m == nil {
		return
	}
	delete(m.viewers, v)
	if len(m.viewers) == 0 {
		m.view = identity.SessionViewID{}
		m.tell()
	}
	s.forget(at, m)
}

// meet returns the meeting of an agent. The caller holds the lock.
func (s *Service) meet(at agent) *meeting {
	m := s.meetings[at]
	if m == nil {
		m = &meeting{viewers: map[*viewing]struct{}{}, attending: map[*attending]struct{}{}}
		s.meetings[at] = m
	}
	return m
}

// forget drops a meeting nobody is in. The caller holds the lock.
func (s *Service) forget(at agent, m *meeting) {
	if len(m.viewers) == 0 && len(m.attending) == 0 {
		delete(s.meetings, at)
	}
}

func (m *meeting) wanted() sessionview.Wanted {
	if m == nil || m.view.IsZero() {
		return sessionview.Wanted{}
	}
	out := sessionview.Wanted{View: m.view}
	for v := range m.viewers {
		out.Entries = max(out.Entries, v.entries)
	}
	return out
}

func (m *meeting) tell() {
	for a := range m.attending {
		signal(a.changed)
	}
}

func signal(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default: // already waiting to be heard
	}
}

type attending struct {
	changed chan struct{}
	wanted  func() sessionview.Wanted
	close   func()
}

// Wanted implements sessionview.Attending.
func (a *attending) Wanted() sessionview.Wanted { return a.wanted() }

// Changed implements sessionview.Attending.
func (a *attending) Changed() <-chan struct{} { return a.changed }

// Close implements sessionview.Attending.
func (a *attending) Close() { a.close() }

type viewing struct {
	entries int
	ready   chan struct{}
	done    chan struct{}
	close   func()

	mu      sync.Mutex
	ended   bool
	waiting sessionview.Backlog
}

func (v *viewing) add(u sessionview.Update) {
	v.mu.Lock()
	fits := v.waiting.Add(u)
	v.mu.Unlock()
	if !fits {
		v.end()
		return
	}
	signal(v.ready)
}

func (v *viewing) end() {
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.ended {
		v.ended = true
		close(v.done)
	}
}

// Ready implements sessionview.Viewing.
func (v *viewing) Ready() <-chan struct{} { return v.ready }

// Done implements sessionview.Viewing.
func (v *viewing) Done() <-chan struct{} { return v.done }

// Close implements sessionview.Viewing.
func (v *viewing) Close() { v.close() }

// Take implements sessionview.Viewing.
func (v *viewing) Take() []sessionview.Update {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.waiting.Take()
}
