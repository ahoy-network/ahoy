package messagemem

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// MarkRead implements message.Repository.
func (r *Repository) MarkRead(_ context.Context, tenant identity.TenantID, in identity.RoomID, user identity.UserID, read message.Read) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !read.Thread.IsZero() && r.find(tenant, in, func(m message.Message) bool { return m.ID == read.Thread }) < 0 {
		return nil
	}
	if s, ok := r.streams[in]; ok && s.Tenant == tenant {
		key := reader{in, user, read.Thread}
		r.reads[key] = max(r.reads[key], min(read.Seq, s.Seq))
	}
	return nil
}

// MarkThreadsRead implements message.Repository.
func (r *Repository) MarkThreadsRead(_ context.Context, tenant identity.TenantID, rooms []identity.RoomID, user identity.UserID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, in := range rooms {
		if s, ok := r.streams[in]; ok && s.Tenant == tenant {
			r.threads[reader{room: in, user: user}] = s.Seq
		}
	}
	return nil
}

// ReadUpTo implements message.Repository.
func (r *Repository) ReadUpTo(_ context.Context, tenant identity.TenantID, in identity.RoomID, user identity.UserID, thread identity.MessageID) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s, ok := r.streams[in]; !ok || s.Tenant != tenant {
		return 0, nil
	}
	read := r.reads[reader{in, user, thread}]
	if !thread.IsZero() {
		read = max(read, r.threads[reader{room: in, user: user}])
	}
	return read, nil
}

// unread returns what user has not read of a thread, or of what is outside.
func (r *Repository) unread(tenant identity.TenantID, user identity.UserID, x message.Membership, match func(message.Message) bool) []message.Message {
	return r.filter(tenant, x.Room, func(m message.Message) bool {
		thread := m.Thread
		if x.OnlyPeople {
			thread = identity.MessageID{}
		}
		read := r.reads[reader{x.Room, user, thread}]
		if !thread.IsZero() {
			read = max(read, r.threads[reader{room: x.Room, user: user}])
		}
		return match(m) && m.Seq > read && m.CreatedAt.After(x.Since) && m.DeletedAt == nil && !m.By(room.Participant{User: user}) &&
			(!x.OnlyPeople || m.Author.Workspace.IsZero())
	})
}

// Unread implements message.Repository.
func (r *Repository) Unread(_ context.Context, tenant identity.TenantID, user identity.UserID, rooms []message.Membership) ([]message.Unread, error) {
	me := room.Participant{User: user}
	out := []message.Unread{}
	for _, x := range rooms {
		u, mine := message.Unread{Room: x.Room}, map[identity.MessageID]bool{}
		for _, m := range r.threadsIn(tenant, user, x) {
			mine[m.ID] = true
		}
		for _, m := range r.unread(tenant, user, x, func(message.Message) bool { return true }) {
			switch {
			case m.Thread.IsZero() || x.OnlyPeople:
				u.Messages++
				if slices.ContainsFunc(m.Mentions, func(x message.Mention) bool { return x.Participant == me }) {
					u.Mentions++
				}
			case mine[m.Thread]:
				u.Threads++
			}
		}
		if u.Messages+u.Threads > 0 {
			out = append(out, u)
		}
	}
	slices.SortFunc(out, func(a, b message.Unread) int { return strings.Compare(a.Room.String(), b.Room.String()) })
	return out, nil
}

// threadsIn returns the messages that began a thread of user in a room.
func (r *Repository) threadsIn(tenant identity.TenantID, user identity.UserID, x message.Membership) []message.Message {
	said := r.filter(tenant, x.Room, func(message.Message) bool { return true })
	return slices.DeleteFunc(slices.Clone(said), func(q message.Message) bool {
		theirs := x.Direct || q.Source != "" || slices.ContainsFunc(said, func(m message.Message) bool {
			return (m.ID == q.ID || m.Thread == q.ID) && (m.Author.User == user ||
				slices.ContainsFunc(m.Mentions, func(c message.Mention) bool { return c.User == user }))
		})
		return q.Replies == 0 || !theirs
	})
}

// Threads implements message.Repository.
func (r *Repository) Threads(_ context.Context, tenant identity.TenantID, user identity.UserID, rooms []message.Membership, page query.Pagination) ([]message.Message, bool, error) {
	page = page.Normalize()
	out := []message.Message{}
	for _, x := range rooms {
		out = append(out, r.threadsIn(tenant, user, x)...)
	}
	slices.SortFunc(out, func(a, b message.Message) int {
		return cmp.Or(b.LastReplyAt.Compare(*a.LastReplyAt), strings.Compare(a.ID.String(), b.ID.String()))
	})
	out = out[min(page.Offset, len(out)):]
	return out[:min(page.Limit, len(out))], len(out) > page.Limit, nil
}

// SumUp implements message.Repository.
func (r *Repository) SumUp(_ context.Context, tenant identity.TenantID, user identity.UserID, rooms []message.Membership, roots []identity.MessageID) ([]message.ThreadSum, error) {
	type author struct {
		room.Participant
		source, name, id string
	}
	out := []message.ThreadSum{}
	for _, x := range rooms {
		for _, root := range roots {
			in := func(m message.Message) bool { return m.Thread == root && m.DeletedAt == nil }
			said := r.filter(tenant, x.Room, in)
			if len(said) == 0 {
				continue
			}
			slices.SortFunc(said, func(a, b message.Message) int { return cmp.Compare(b.Seq, a.Seq) })
			t, seen := message.ThreadSum{Root: root, Unread: len(r.unread(tenant, user, x, in))}, map[author]bool{}
			for _, m := range said {
				who := author{m.Author.Participant, m.Source, m.Outsider, m.OutsiderID}
				if !seen[who] && len(t.Last) < message.MaxTalkAuthors {
					t.Last = append(t.Last, m.ID)
				}
				seen[who] = true
			}
			out = append(out, t)
		}
	}
	slices.SortFunc(out, func(a, b message.ThreadSum) int { return strings.Compare(a.Root.String(), b.Root.String()) })
	return out, nil
}
