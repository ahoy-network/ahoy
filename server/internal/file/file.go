// Package file is the Files domain: what people and agents attach to their
// messages, what each team allows, and how much room there is for it. Ahoy
// keeps and gives back the content as it came; it never opens or runs it.
package file

import (
	"strings"
	"time"
	"unicode"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Limits.
const (
	// PartBytes is the most that is uploaded or read at once.
	PartBytes  = 512 << 10
	MaxNameLen = 200
	// Unsent is how long a file waits to be sent before it may go.
	Unsent = 24 * time.Hour
)

// Info is what a message says of a file.
type Info struct {
	ID   identity.FileID `json:"id"`
	Name string          `json:"name"`
	Size int64           `json:"size"`
	// Type is set only for an image a browser may show.
	Type   string `json:"type,omitempty"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
}

// File is a file on its way to a message, or in one.
type File struct {
	Info
	Tenant    identity.TenantID
	Owner     identity.UserID      // who uploaded it, or the owner of the agent that did
	Workspace identity.WorkspaceID // the agent; zero for a person
	Received  int64
	Room      identity.RoomID // where it goes; zero until it is claimed
	Draft     identity.DraftID
	Message   identity.MessageID
	CreatedAt time.Time
	ExpiresAt *time.Time // nil once something keeps it
}

// Ready reports whether all of it arrived. It never changes after that.
func (f File) Ready() bool { return f.Received == f.Size }

// By is who uploads a file or sends it. Workspace is zero for a person.
type By struct {
	User      identity.UserID
	Workspace identity.WorkspaceID
}

// IsAgent tells an agent from a person.
func (b By) IsAgent() bool { return !b.Workspace.IsZero() }

// Upload is the input to start uploading a file.
type Upload struct {
	Name string
	Size int64
}

// Clean is the name as it is kept: the last part of a path, without characters
// that hide what the rest says.
func Clean(name string) string {
	name = name[strings.LastIndexAny(name, `/\`)+1:]
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == unicode.ReplacementChar {
			return -1
		}
		return r
	}, name))
}

// Validate checks the input.
func (u Upload) Validate() error {
	name := Clean(u.Name)
	if name == "" || name == "." || name == ".." || len([]rune(name)) > MaxNameLen {
		return errx.Validation("the name of a file must have between 1 and 200 characters").WithDetail("field", "name")
	}
	if u.Size <= 0 {
		return errx.Validation("the file is empty").WithDetail("field", "size")
	}
	return nil
}

// Part is some of the content, from an offset.
type Part struct {
	Offset int64
	Data   []byte
}

// Validate checks the input.
func (p Part) Validate() error {
	if p.Offset < 0 || len(p.Data) == 0 || len(p.Data) > PartBytes {
		return errx.Validation("send between 1 byte and 512 KB at a time, from an offset")
	}
	return nil
}

// Claim is the input to send files: who does, where, and the draft they waited
// in, if they did.
type Claim struct {
	By    By
	Room  identity.RoomID
	Files []identity.FileID
	Draft identity.DraftID
	// ToOwner says that the room is the direct message of an agent and its
	// owner, who approves nothing that is only for them.
	ToOwner bool
}

// Validate checks the input.
func (c Claim) Validate() error {
	if len(c.Files) == 0 || c.Room.IsZero() {
		return errx.Validation("say which files go, and where")
	}
	return nil
}

// Take returns the file as claimed, or why it cannot be sent.
func (f File) Take(c Claim, p Policy, at time.Time) (File, error) {
	switch {
	case f.Owner != c.By.User, c.By.IsAgent() && f.Workspace != c.By.Workspace:
		return f, NotFound()
	case !f.Ready():
		return f, errx.Conflict(f.Name + " has not finished uploading")
	case !f.Message.IsZero():
		return f, Sent()
	case !f.Draft.IsZero() && f.Draft != c.Draft:
		return f, errx.Conflict(f.Name + " is already waiting to be sent; upload it again to send it elsewhere")
	}
	if err := p.fits(f.Size); err != nil {
		return f, err
	}
	expires := at.Add(Unsent)
	f.Room, f.Draft = c.Room, c.Draft
	if f.ExpiresAt != nil {
		f.ExpiresAt = &expires
	}
	return f, nil
}

// NotFound is the answer for no file, or one the caller may not reach.
func NotFound() error { return errx.NotFound("file not found") }

// Sent is the answer for a file that is in a message already.
func Sent() error {
	return errx.Conflict("that file was already sent; upload it again to send it elsewhere")
}

// IDs are the ids of files.
func IDs(files []Info) []identity.FileID {
	out := make([]identity.FileID, len(files))
	for i, f := range files {
		out[i] = f.ID
	}
	return out
}
