package file

import (
	"context"
	"io"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Commands change files.
type Commands interface {
	// Start announces a file. It is NotFound to anyone but who started it until
	// it is in a message.
	Start(ctx context.Context, tenant identity.TenantID, by By, input Upload) (File, error)
	// Append adds the next part. One that arrived before changes nothing, so it
	// is safe to repeat; one that leaves a gap is a Conflict.
	Append(ctx context.Context, tenant identity.TenantID, by By, id identity.FileID, input Part) (File, error)
	// Cancel throws away a file that nobody sent. Safe to repeat.
	Cancel(ctx context.Context, tenant identity.TenantID, by By, id identity.FileID) error
	// SetPolicy changes what the team allows. What was sent stays.
	SetPolicy(ctx context.Context, tenant identity.TenantID, admin identity.UserID, input Policy) (Policy, error)

	// The rest is for other domains, which answer for who may.

	// Claim takes files for a message or a draft, and returns them in order. An
	// agent that has to ask only sends what waited in a draft.
	Claim(ctx context.Context, tenant identity.TenantID, input Claim) ([]Info, error)
	// KeepSent keeps the files of a message for as long as it lasts.
	KeepSent(ctx context.Context, tenant identity.TenantID, message identity.MessageID, files []identity.FileID) error
	// KeepWaiting keeps the files of a draft until it is decided.
	KeepWaiting(ctx context.Context, tenant identity.TenantID, draft identity.DraftID, files []identity.FileID) error
	// DropSent deletes the files of a deleted message.
	DropSent(ctx context.Context, tenant identity.TenantID, message identity.MessageID, files []identity.FileID) error
	// DropWaiting deletes the files of a draft that will not be sent.
	DropWaiting(ctx context.Context, tenant identity.TenantID, draft identity.DraftID, files []identity.FileID) error
	// ForgetRoom deletes every file of a deleted room.
	ForgetRoom(ctx context.Context, tenant identity.TenantID, room identity.RoomID) error
	// ForgetTeam deletes the content of every file of a deleted team.
	ForgetTeam(ctx context.Context, tenant identity.TenantID) error
}

// Queries read files.
type Queries interface {
	Policy(ctx context.Context, tenant identity.TenantID) (Policy, error)
	// Used is how much the files of the team take.
	Used(ctx context.Context, tenant identity.TenantID) (int64, error)
	// Open returns the content. It is for other domains, which answer for who
	// may read it.
	Open(ctx context.Context, tenant identity.TenantID, id identity.FileID) (io.ReadSeekCloser, error)
	// Thumbnail returns a small copy of an image, with its type and size, or
	// the file itself when it has none. It answers for nobody, like Open.
	Thumbnail(ctx context.Context, tenant identity.TenantID, id identity.FileID) (Info, io.ReadSeekCloser, error)
}

// Repository persists what is known of files. Another tenant's are NotFound.
type Repository interface {
	// Policy returns the default one to a team that never changed it.
	Policy(ctx context.Context, tenant identity.TenantID) (Policy, error)
	// LockPolicy is Policy, and holds the space of the team until the
	// transaction ends.
	LockPolicy(ctx context.Context, tenant identity.TenantID) (Policy, error)
	SavePolicy(ctx context.Context, tenant identity.TenantID, p Policy, by identity.UserID, at time.Time) error
	Used(ctx context.Context, tenant identity.TenantID) (int64, error)

	Create(ctx context.Context, f File) error
	Find(ctx context.Context, tenant identity.TenantID, id identity.FileID) (File, error)
	// Lock is Find, and holds the file until the transaction ends. Every change
	// takes it first.
	Lock(ctx context.Context, tenant identity.TenantID, id identity.FileID) (File, error)
	// Update stores what arrived, what it is, where it is and until when.
	Update(ctx context.Context, f File) error
	Delete(ctx context.Context, tenant identity.TenantID, id identity.FileID) error
	// Expired returns up to limit files that nothing kept in time.
	Expired(ctx context.Context, tenant identity.TenantID, now time.Time, limit int) ([]identity.FileID, error)
	// InRoom returns up to limit files of a room.
	InRoom(ctx context.Context, tenant identity.TenantID, room identity.RoomID, limit int) ([]identity.FileID, error)
}

// Storage keeps the content.
type Storage interface {
	// Write puts data at an offset. Writing the same again is harmless.
	Write(ctx context.Context, tenant identity.TenantID, id identity.FileID, offset int64, data []byte) error
	// Open returns NotFound when there is none.
	Open(ctx context.Context, tenant identity.TenantID, id identity.FileID) (io.ReadSeekCloser, error)
	// WriteThumbnail keeps the small copy of a file, whole or not at all.
	WriteThumbnail(ctx context.Context, tenant identity.TenantID, id identity.FileID, data []byte) error
	// OpenThumbnail returns NotFound when there is none.
	OpenThumbnail(ctx context.Context, tenant identity.TenantID, id identity.FileID) (io.ReadSeekCloser, error)
	// Delete takes the thumbnail along. It is safe to repeat, and so is
	// DeleteAll.
	Delete(ctx context.Context, tenant identity.TenantID, id identity.FileID) error
	// DeleteAll deletes everything of a tenant.
	DeleteAll(ctx context.Context, tenant identity.TenantID) error
}
