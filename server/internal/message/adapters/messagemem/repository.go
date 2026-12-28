// Package messagemem is an in-memory message.Repository for unit tests. The
// shared contract suite keeps it aligned with the Postgres adapter.
package messagemem

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

type reader struct {
	room identity.RoomID
	user identity.UserID
}

// Repository is an in-memory message.Repository.
type Repository struct {
	mu       sync.Mutex
	streams  map[identity.RoomID]message.Stream
	messages []message.Message
	reads    map[reader]int64
}

var _ message.Repository = (*Repository)(nil)

// New returns an empty repository.
func New() *Repository {
	return &Repository{streams: map[identity.RoomID]message.Stream{}, reads: map[reader]int64{}}
}

// find expects the caller to hold the lock.
func (r *Repository) find(tenant identity.TenantID, in identity.RoomID, match func(message.Message) bool) int {
	return slices.IndexFunc(r.messages, func(m message.Message) bool { return m.Tenant == tenant && m.Room == in && match(m) })
}

func (r *Repository) one(tenant identity.TenantID, in identity.RoomID, match func(message.Message) bool) (message.Message, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := r.find(tenant, in, match)
	if i < 0 {
		return message.Message{}, errx.NotFound("message not found")
	}
	return r.messages[i], nil
}

func (r *Repository) filter(tenant identity.TenantID, in identity.RoomID, match func(message.Message) bool) []message.Message {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []message.Message{}
	for _, m := range r.messages {
		if m.Tenant == tenant && m.Room == in && match(m) {
			out = append(out, m)
		}
	}
	return out
}

// Lock implements message.Repository, without holding anything.
func (r *Repository) Lock(_ context.Context, tenant identity.TenantID, in identity.RoomID) (message.Stream, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.streams[in]
	if !ok {
		s = message.Stream{Tenant: tenant, Room: in}
		r.streams[in] = s
	}
	if s.Tenant != tenant {
		return message.Stream{}, errx.NotFound("conversation not found")
	}
	return s, nil
}

// Stream implements message.Repository.
func (r *Repository) Stream(_ context.Context, tenant identity.TenantID, in identity.RoomID) (message.Stream, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s := r.streams[in]; s.Tenant == tenant {
		return s, nil
	}
	return message.Stream{Tenant: tenant, Room: in}, nil
}

// UpdateStream implements message.Repository.
func (r *Repository) UpdateStream(_ context.Context, s message.Stream) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.streams[s.Room] = s
	return nil
}

// Add implements message.Repository.
func (r *Repository) Add(_ context.Context, m message.Message) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.messages = append(r.messages, m)
	return nil
}

// Update implements message.Repository.
func (r *Repository) Update(_ context.Context, m message.Message) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := r.find(m.Tenant, m.Room, func(x message.Message) bool { return x.ID == m.ID })
	if i < 0 {
		return errx.NotFound("message not found")
	}
	r.messages[i] = m
	return nil
}

// Find implements message.Repository.
func (r *Repository) Find(_ context.Context, tenant identity.TenantID, in identity.RoomID, id identity.MessageID) (message.Message, error) {
	return r.one(tenant, in, func(m message.Message) bool { return m.ID == id })
}

// FindMany implements message.Repository.
func (r *Repository) FindMany(_ context.Context, tenant identity.TenantID, ids []identity.MessageID) ([]message.Message, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []message.Message{}
	for _, m := range r.messages {
		if m.Tenant == tenant && slices.Contains(ids, m.ID) {
			out = append(out, m)
		}
	}
	return out, nil
}

// FindByKey implements message.Repository.
func (r *Repository) FindByKey(_ context.Context, tenant identity.TenantID, in identity.RoomID, who room.Participant, key string) (message.Message, error) {
	return r.one(tenant, in, func(m message.Message) bool { return m.Author.Participant == who && m.ClientKey == key && key != "" })
}

// List implements message.Repository.
func (r *Repository) List(_ context.Context, tenant identity.TenantID, in identity.RoomID, x message.Range) ([]message.Message, bool, error) {
	found := r.filter(tenant, in, func(m message.Message) bool {
		return m.Thread == x.Thread && (x.Before == 0 || m.Seq < x.Before)
	})
	slices.SortFunc(found, func(a, b message.Message) int { return cmp.Compare(a.Seq, b.Seq) })
	extra := max(len(found)-x.Limit, 0)
	return found[extra:], extra > 0, nil
}

// Changes implements message.Repository.
func (r *Repository) Changes(_ context.Context, tenant identity.TenantID, in identity.RoomID, after int64, limit int) ([]message.Message, bool, error) {
	found := r.filter(tenant, in, func(m message.Message) bool { return m.Rev > after })
	slices.SortFunc(found, func(a, b message.Message) int { return cmp.Compare(a.Rev, b.Rev) })
	return found[:min(limit, len(found))], len(found) > limit, nil
}

// MarkRead implements message.Repository.
func (r *Repository) MarkRead(_ context.Context, tenant identity.TenantID, in identity.RoomID, user identity.UserID, seq int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s, ok := r.streams[in]; ok && s.Tenant == tenant {
		key := reader{in, user}
		r.reads[key] = max(r.reads[key], min(seq, s.Seq))
	}
	return nil
}

// Unread implements message.Repository.
func (r *Repository) Unread(_ context.Context, tenant identity.TenantID, user identity.UserID, rooms []message.Membership) ([]message.Unread, error) {
	me := room.Participant{User: user}
	out := []message.Unread{}
	for _, x := range rooms {
		r.mu.Lock()
		read := r.reads[reader{x.Room, user}]
		r.mu.Unlock()
		found := r.filter(tenant, x.Room, func(m message.Message) bool {
			return m.Seq > read && m.CreatedAt.After(x.Since) && m.DeletedAt == nil && m.Author.Participant != me
		})
		if len(found) == 0 {
			continue
		}
		u := message.Unread{Room: x.Room, Messages: len(found)}
		for _, m := range found {
			if slices.ContainsFunc(m.Mentions, func(x message.Mention) bool { return x.Participant == me }) {
				u.Mentions++
			}
		}
		out = append(out, u)
	}
	slices.SortFunc(out, func(a, b message.Unread) int { return strings.Compare(a.Room.String(), b.Room.String()) })
	return out, nil
}
