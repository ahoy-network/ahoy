package gatewaysvc

import (
	"context"
	"io"
	"maps"
	"sync"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/gateway"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// downloadPass is how long a download goes on before its owner is asked about
// again. It comes in many parts, and asking for each is more than iamkit takes.
const downloadPass = time.Minute

type download struct {
	agent room.Participant
	file  identity.FileID
}

// downloads are the ones whose owner was found in the team a moment ago.
type downloads struct {
	mu    sync.Mutex
	until map[download]time.Time
}

func (d *downloads) goesOn(one download) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return time.Now().Before(d.until[one])
}

func (d *downloads) start(one download) {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := time.Now()
	maps.DeleteFunc(d.until, func(_ download, until time.Time) bool { return !now.Before(until) })
	d.until[one] = now.Add(downloadPass)
}

// StartFile announces a file the agent will send.
func (s *Service) StartFile(ctx context.Context, a gateway.Agent, input file.Upload) (file.File, error) {
	if err := input.Validate(); err != nil {
		return file.File{}, err
	}
	if err := s.require(ctx, a, permission.MessageSend); err != nil {
		return file.File{}, err
	}
	w, err := s.workspace(ctx, a)
	if err != nil {
		return file.File{}, err
	}
	if w.Files == file.AgentsNone {
		return file.File{}, file.AgentsRefused()
	}
	return s.uploading.Start(ctx, a.Tenant, file.By(a.Participant()), input)
}

// AppendFile adds the next part. The owner was asked about when it was
// announced, and is again when it is sent: until then nobody else gets it.
func (s *Service) AppendFile(ctx context.Context, a gateway.Agent, id identity.FileID, input file.Part) (file.File, error) {
	if err := input.Validate(); err != nil {
		return file.File{}, err
	}
	return s.uploading.Append(ctx, a.Tenant, file.By(a.Participant()), id, input)
}

// File returns a file of a message the agent may read, or of one its owner
// asked it about.
func (s *Service) File(ctx context.Context, a gateway.Agent, id identity.FileID, from int64) (file.Info, io.ReadSeekCloser, error) {
	if d := (download{agent: a.Participant(), file: id}); from == 0 || !s.downloads.goesOn(d) {
		if err := s.require(ctx, a, permission.RoomRead); err != nil {
			return file.Info{}, nil, err
		}
		s.downloads.start(d)
	}
	f, content, err := s.messages.File(ctx, a.Tenant, a.Participant(), id)
	var e *errx.Error
	if errx.As(err, &e) && e.Type == errx.TypeNotFound {
		return s.drafts.AskedFile(ctx, a.Tenant, a.Participant(), id)
	}
	return f, content, err
}
