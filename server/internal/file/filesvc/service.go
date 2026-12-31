// Package filesvc implements file.Commands and file.Queries.
package filesvc

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/txn"
)

// batch is how many files are deleted for each time they are looked for.
const batch = 100

// Service orchestrates the file use cases.
type Service struct {
	repo    file.Repository
	storage file.Storage
	tx      txn.Runner
	events  event.Publisher
	now     func() time.Time

	shrinking chan struct{} // holds whoever makes a thumbnail
}

var (
	_ file.Commands = (*Service)(nil)
	_ file.Queries  = (*Service)(nil)
)

// New builds the service.
func New(repo file.Repository, storage file.Storage, tx txn.Runner, events event.Publisher) *Service {
	return &Service{
		repo: repo, storage: storage, tx: tx, events: events, shrinking: make(chan struct{}, 1),
		now: func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) },
	}
}

// WithClock replaces the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service { s.now = now; return s }

func isNotFound(err error) bool {
	var ex *errx.Error
	return errors.As(err, &ex) && ex.Type == errx.TypeNotFound
}

// Policy returns what the team allows.
func (s *Service) Policy(ctx context.Context, tenant identity.TenantID) (file.Policy, error) {
	return s.repo.Policy(ctx, tenant)
}

// Used returns how much the files of the team take.
func (s *Service) Used(ctx context.Context, tenant identity.TenantID) (int64, error) {
	return s.repo.Used(ctx, tenant)
}

// SetPolicy changes what the team allows.
func (s *Service) SetPolicy(ctx context.Context, tenant identity.TenantID, admin identity.UserID, input file.Policy) (file.Policy, error) {
	if err := input.Validate(); err != nil {
		return file.Policy{}, err
	}
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		current, err := s.repo.LockPolicy(ctx, tenant)
		if err != nil || current == input {
			return err
		}
		at := s.now()
		if err := s.repo.SavePolicy(ctx, tenant, input, admin, at); err != nil {
			return err
		}
		return s.events.Publish(ctx, file.NewPolicyChanged(tenant, admin, input, at))
	})
	return input, err
}

// Start announces a file. What nobody sent in time makes room for it.
func (s *Service) Start(ctx context.Context, tenant identity.TenantID, by file.By, input file.Upload) (file.File, error) {
	if err := input.Validate(); err != nil {
		return file.File{}, err
	}
	policy, err := s.repo.Policy(ctx, tenant)
	if err != nil {
		return file.File{}, err
	}
	if err := policy.Allows(by); err != nil {
		return file.File{}, err
	}
	at := s.now()
	err = s.deleteAll(ctx, tenant, func(f file.File) bool { return f.ExpiresAt != nil && !f.ExpiresAt.After(at) }, func(ctx context.Context) ([]identity.FileID, error) {
		return s.repo.Expired(ctx, tenant, at, batch)
	})
	if err != nil {
		return file.File{}, err
	}
	expires := at.Add(file.Unsent)
	f := file.File{
		Info: file.Info{ID: identity.NewFileID(), Name: file.Clean(input.Name), Size: input.Size}, Tenant: tenant,
		Owner: by.User, Workspace: by.Workspace, CreatedAt: at, ExpiresAt: &expires,
	}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		policy, err := s.repo.LockPolicy(ctx, tenant)
		if err != nil {
			return err
		}
		used, err := s.repo.Used(ctx, tenant)
		if err != nil {
			return err
		}
		if err := policy.Room(f.Size, used); err != nil {
			return err
		}
		return s.repo.Create(ctx, f)
	})
	return f, err
}

// mine is NotFound for the file of someone else, and of someone else's agent.
func mine(f file.File, by file.By) error {
	if f.Owner != by.User || f.Workspace != by.Workspace {
		return file.NotFound()
	}
	return nil
}

// Append adds the next part. It is written while the file is held, so that
// nothing changes a file that is complete: who approves one reads what goes.
func (s *Service) Append(ctx context.Context, tenant identity.TenantID, by file.By, id identity.FileID, input file.Part) (file.File, error) {
	if err := input.Validate(); err != nil {
		return file.File{}, err
	}
	var f file.File
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		var err error
		if f, err = s.repo.Lock(ctx, tenant, id); err != nil {
			return err
		}
		if err := mine(f, by); err != nil {
			return err
		}
		end := input.Offset + int64(len(input.Data))
		switch {
		case end > f.Size:
			return errx.Validation("this is more than the size the file was said to have")
		case end <= f.Received:
			return nil
		case input.Offset != f.Received:
			return errx.Conflict("send the part that follows what arrived").WithDetail("received", f.Received)
		}
		if err := s.storage.Write(ctx, tenant, id, input.Offset, input.Data); err != nil {
			return err
		}
		f.Received = end
		if f.Ready() {
			if f, err = s.look(ctx, f); err != nil {
				return err
			}
		}
		return s.repo.Update(ctx, f)
	})
	return f, err
}

func (s *Service) look(ctx context.Context, f file.File) (file.File, error) {
	content, err := s.storage.Open(ctx, f.Tenant, f.ID)
	if err != nil {
		return f, err
	}
	defer func() { _ = content.Close() }()
	return f.Look(content), nil
}

// Cancel throws away a file that nobody sent.
func (s *Service) Cancel(ctx context.Context, tenant identity.TenantID, by file.By, id identity.FileID) error {
	f, err := s.repo.Find(ctx, tenant, id)
	if isNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := mine(f, by); err != nil {
		return err
	}
	return s.delete(ctx, tenant, id, func(f file.File) bool { return f.Room.IsZero() })
}

// Claim takes files for a message or a draft.
func (s *Service) Claim(ctx context.Context, tenant identity.TenantID, input file.Claim) ([]file.Info, error) {
	if err := input.Validate(); err != nil {
		return nil, err
	}
	policy, err := s.repo.Policy(ctx, tenant)
	if err != nil {
		return nil, err
	}
	if err := policy.Allows(input.By); err != nil {
		return nil, err
	}
	if input.By.IsAgent() && policy.Agents == file.AgentsAsk && input.Draft.IsZero() && !input.ToOwner {
		return nil, errx.Forbidden("the owner of this agent has to approve each file it sends")
	}
	found := map[identity.FileID]file.Info{}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		for _, id := range inOrder(input.Files) {
			f, err := s.repo.Lock(ctx, tenant, id)
			if err != nil {
				return err
			}
			if f, err = f.Take(input, policy, s.now()); err != nil {
				return err
			}
			if err := s.repo.Update(ctx, f); err != nil {
				return err
			}
			found[id] = f.Info
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	out := make([]file.Info, len(input.Files))
	for i, id := range input.Files {
		out[i] = found[id]
	}
	return out, nil
}

// inOrder is the order in which files are locked, so that two who lock the same
// ones do not wait for each other.
func inOrder(ids []identity.FileID) []identity.FileID {
	return slices.SortedFunc(slices.Values(ids), func(a, b identity.FileID) int { return strings.Compare(a.String(), b.String()) })
}

// keep makes files last. next reports whether one is still what it was.
func (s *Service) keep(ctx context.Context, tenant identity.TenantID, ids []identity.FileID, next func(*file.File) bool) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		for _, id := range inOrder(ids) {
			f, err := s.repo.Lock(ctx, tenant, id)
			if isNotFound(err) {
				continue
			}
			if err != nil {
				return err
			}
			if !next(&f) {
				continue
			}
			f.ExpiresAt = nil
			if err := s.repo.Update(ctx, f); err != nil {
				return err
			}
		}
		return nil
	})
}

// KeepSent keeps the files of a message.
func (s *Service) KeepSent(ctx context.Context, tenant identity.TenantID, message identity.MessageID, files []identity.FileID) error {
	return s.keep(ctx, tenant, files, func(f *file.File) bool { f.Message = message; return true })
}

// KeepWaiting keeps the files of a draft.
func (s *Service) KeepWaiting(ctx context.Context, tenant identity.TenantID, draft identity.DraftID, files []identity.FileID) error {
	return s.keep(ctx, tenant, files, func(f *file.File) bool { return f.Draft == draft && f.Message.IsZero() })
}

// delete deletes a file if it is still what it was. The content goes first: a
// file that is known and has none is deleted by trying again.
func (s *Service) delete(ctx context.Context, tenant identity.TenantID, id identity.FileID, still func(file.File) bool) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		f, err := s.repo.Lock(ctx, tenant, id)
		if isNotFound(err) {
			return nil
		}
		if err != nil || !still(f) {
			return err
		}
		if err := s.storage.Delete(ctx, tenant, id); err != nil {
			return err
		}
		return s.repo.Delete(ctx, tenant, id)
	})
}

// deleteAll deletes what find returns until it returns less than a batch.
func (s *Service) deleteAll(ctx context.Context, tenant identity.TenantID, still func(file.File) bool, find func(context.Context) ([]identity.FileID, error)) error {
	for {
		ids, err := find(ctx)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if err := s.delete(ctx, tenant, id, still); err != nil {
				return err
			}
		}
		if len(ids) < batch {
			return nil
		}
	}
}

// DropSent deletes the files of a deleted message.
func (s *Service) DropSent(ctx context.Context, tenant identity.TenantID, message identity.MessageID, files []identity.FileID) error {
	for _, id := range files {
		if err := s.delete(ctx, tenant, id, func(f file.File) bool { return f.Message == message || f.Message.IsZero() }); err != nil {
			return err
		}
	}
	return nil
}

// DropWaiting deletes the files of a draft that will not be sent.
func (s *Service) DropWaiting(ctx context.Context, tenant identity.TenantID, draft identity.DraftID, files []identity.FileID) error {
	for _, id := range files {
		if err := s.delete(ctx, tenant, id, func(f file.File) bool { return f.Draft == draft && f.Message.IsZero() }); err != nil {
			return err
		}
	}
	return nil
}

// ForgetRoom deletes every file of a deleted room.
func (s *Service) ForgetRoom(ctx context.Context, tenant identity.TenantID, room identity.RoomID) error {
	return s.deleteAll(ctx, tenant, func(f file.File) bool { return f.Room == room }, func(ctx context.Context) ([]identity.FileID, error) {
		return s.repo.InRoom(ctx, tenant, room, batch)
	})
}

// Open returns the content of a complete file.
func (s *Service) Open(ctx context.Context, tenant identity.TenantID, id identity.FileID) (io.ReadSeekCloser, error) {
	f, err := s.repo.Find(ctx, tenant, id)
	if err != nil {
		return nil, err
	}
	if !f.Ready() {
		return nil, file.NotFound()
	}
	return s.storage.Open(ctx, tenant, id)
}

// Thumbnail returns the small copy of an image. The first who asks for it waits
// for it to be made: many are never seen.
func (s *Service) Thumbnail(ctx context.Context, tenant identity.TenantID, id identity.FileID) (file.Info, io.ReadSeekCloser, error) {
	f, err := s.repo.Find(ctx, tenant, id)
	if err != nil {
		return file.Info{}, nil, err
	}
	if !f.Ready() {
		return file.Info{}, nil, file.NotFound()
	}
	if f.HasThumbnail() {
		small, err := s.storage.OpenThumbnail(ctx, tenant, id)
		if isNotFound(err) {
			small, err = s.shrink(ctx, f)
		}
		if err == nil {
			return thumbnail(f.Info, small)
		}
		if isNotFound(err) || ctx.Err() != nil {
			return file.Info{}, nil, err
		}
		// The image itself is as good, only heavier.
	}
	content, err := s.storage.Open(ctx, tenant, id)
	return f.Info, content, err
}

func thumbnail(of file.Info, content io.ReadSeekCloser) (file.Info, io.ReadSeekCloser, error) {
	head := make([]byte, 4)
	_, err := io.ReadFull(content, head)
	if err == nil {
		of.Size, err = content.Seek(0, io.SeekEnd)
	}
	if err == nil {
		_, err = content.Seek(0, io.SeekStart)
	}
	if err != nil {
		return file.Info{}, nil, errx.Wrap(errors.Join(err, content.Close()), "read thumbnail", errx.TypeInternal)
	}
	of.Type = file.TypeOfThumbnail(head)
	return of, content, nil
}

// shrinkWait is how long someone waits for the thumbnails of others before they
// get the image itself.
const shrinkWait = 5 * time.Second

// shrink makes a thumbnail and keeps it. One at a time: a photo takes a hundred
// times more memory than disk.
func (s *Service) shrink(ctx context.Context, f file.File) (io.ReadSeekCloser, error) {
	select {
	case s.shrinking <- struct{}{}:
		defer func() { <-s.shrinking }()
	case <-time.After(shrinkWait):
		return nil, errx.Business("too many thumbnails are being made")
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	// Someone else may have asked for it meanwhile.
	if done, err := s.storage.OpenThumbnail(ctx, f.Tenant, f.ID); !isNotFound(err) {
		return done, err
	}
	content, err := s.storage.Open(ctx, f.Tenant, f.ID)
	if err != nil {
		return nil, err
	}
	small, err := f.Shrink(content)
	if err = errors.Join(err, content.Close()); err != nil {
		return nil, err
	}
	// Under its lock, so that none is left of a file that was deleted.
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if _, err := s.repo.Lock(ctx, f.Tenant, f.ID); err != nil {
			return err
		}
		return s.storage.WriteThumbnail(ctx, f.Tenant, f.ID, small.Data)
	})
	if err != nil {
		return nil, err
	}
	return s.storage.OpenThumbnail(ctx, f.Tenant, f.ID)
}

// ForgetTeam deletes the content of every file of a deleted team.
func (s *Service) ForgetTeam(ctx context.Context, tenant identity.TenantID) error {
	return s.storage.DeleteAll(ctx, tenant)
}
