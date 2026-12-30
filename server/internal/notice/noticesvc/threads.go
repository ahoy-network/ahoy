package noticesvc

import (
	"context"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/notice"
)

const (
	// patience is how long a message waits for the one that is beginning its
	// thread. Past it, whoever was posting that one is not there any more.
	patience  = 5 * time.Second
	lookAgain = 20 * time.Millisecond
)

// post says something in the room of a source, in its thread if it has one.
// Posting belongs to another domain, so the thread is reserved first and its
// message written down after: a cut leaves it to whoever comes next.
func (s *Service) post(ctx context.Context, source notice.Source, said notice.Said, p message.Post) (identity.MessageID, error) {
	if p.ClientKey == "" {
		p.ClientKey = notice.NewClientKey()
	}
	p.Via = source.ID
	who := charge(source)
	if said.Thread == "" {
		p.Body = notice.Titled(said.Title, p.Body)
		posted, err := s.messages.Post(ctx, source.Tenant, who, source.Room, p)
		return posted.ID, err
	}
	t := notice.Thread{Tenant: source.Tenant, Source: source.ID, Room: source.Room, Name: said.Thread, Opener: p.ClientKey, CreatedAt: s.now()}
	root, err := s.root(ctx, source, t)
	if err != nil {
		return root, err
	}
	if p.Thread = root; root.IsZero() {
		p.Body = notice.Titled(said.Title, p.Body)
	}
	posted, err := s.messages.Post(ctx, source.Tenant, who, source.Room, p)
	if err != nil || !root.IsZero() {
		return posted.ID, err
	}
	t.Message = posted.ID
	if err := s.repo.Began(ctx, t); err != nil {
		return posted.ID, err
	}
	if posted.DeletedAt != nil { // sent again after someone deleted it
		return posted.ID, s.repo.ForgetThread(ctx, t.Tenant, t.Message)
	}
	return posted.ID, nil
}

// root returns the message that began a thread, or zero for t to begin it.
func (s *Service) root(ctx context.Context, source notice.Source, t notice.Thread) (identity.MessageID, error) {
	for waited := time.Duration(0); ; waited += lookAgain {
		now, err := s.repo.Reserve(ctx, t)
		if isType(err, errx.TypeNotFound) {
			return now.Message, notice.ErrNobody() // it was moved meanwhile: trying again finds where
		}
		if err != nil || !now.Message.IsZero() || now.Opener == t.Opener {
			return now.Message, err
		}
		if waited < patience && s.now().Sub(now.CreatedAt) < patience {
			select {
			case <-ctx.Done():
				return identity.MessageID{}, ctx.Err()
			case <-time.After(lookAgain):
			}
			continue
		}
		// It was posted, and not written down, or it never was.
		sent, err := s.said.Sent(ctx, source.Tenant, charge(source), source.Room, now.Opener)
		switch {
		case isType(err, errx.TypeNotFound), err == nil && sent.DeletedAt != nil:
			err = s.repo.Reopen(ctx, t, now.Opener)
		case err == nil:
			now.Message = sent.ID
			err = s.repo.Began(ctx, now)
		}
		if err != nil {
			return identity.MessageID{}, err
		}
	}
}

// ForgetThread is for a deleted message.
func (s *Service) ForgetThread(ctx context.Context, tenant identity.TenantID, message identity.MessageID) error {
	return s.repo.ForgetThread(ctx, tenant, message)
}
