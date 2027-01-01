// Package picture holds the picture of each person, agent and team: a small
// square, encoded again by the server so that nothing of the uploaded file but
// what it shows is kept or served.
package picture

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/jpeg"
	"image/png"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"golang.org/x/image/draw"
	"golang.org/x/image/webp"
)

// Limits.
const (
	Side        = 256     // of a stored picture, in pixels
	MaxBytes    = 1 << 20 // of an upload
	MaxSide     = 2048    // of an upload, in pixels: decoded, it takes up to 8 bytes each
	jpegQuality = 88
)

// Kind is what a picture shows.
type Kind string

// Kinds.
const (
	KindPerson Kind = "person"
	KindAgent  Kind = "agent"
	KindTeam   Kind = "team"
)

// Subject is who a picture is of. A team needs no id: it is the tenant.
type Subject struct {
	Kind      Kind
	User      identity.UserID      // of a person
	Workspace identity.WorkspaceID // of an agent
}

// OfPerson is the subject of a person's picture.
func OfPerson(user identity.UserID) Subject { return Subject{Kind: KindPerson, User: user} }

// OfAgent is the subject of an agent's picture.
func OfAgent(workspace identity.WorkspaceID) Subject {
	return Subject{Kind: KindAgent, Workspace: workspace}
}

// OfTeam is the subject of the team's picture.
func OfTeam() Subject { return Subject{Kind: KindTeam} }

// ID is the id of the subject in the tenant.
func (s Subject) ID(tenant identity.TenantID) string {
	switch s.Kind {
	case KindPerson:
		return s.User.String()
	case KindAgent:
		return s.Workspace.String()
	default:
		return tenant.String()
	}
}

// ParseSubject is the subject with that kind and id in the tenant.
func ParseSubject(tenant identity.TenantID, kind Kind, id string) (Subject, error) {
	switch kind {
	case KindPerson:
		user, err := identity.ParseUserID(id)
		return OfPerson(user), err
	case KindAgent:
		workspace, err := identity.ParseWorkspaceID(id)
		return OfAgent(workspace), err
	case KindTeam:
		if id == tenant.String() {
			return OfTeam(), nil
		}
	}
	return Subject{}, NotFound()
}

// Info says that a subject has a picture. Version changes with its content.
type Info struct {
	Subject Subject
	Version string
	Mascot  Mascot // empty when it is an image
}

// Picture is a stored picture.
type Picture struct {
	Tenant identity.TenantID
	Info
	ContentType string
	Data        []byte
	UpdatedAt   time.Time
}

// NotFound is the answer for no picture, or one the caller may not see.
func NotFound() error { return errx.NotFound("picture not found") }

// Upload is a picture as it was sent: PNG, JPEG or WebP.
type Upload struct{ Data []byte }

type format struct {
	magic  func([]byte) bool
	config func(*bytes.Reader) (image.Config, error)
	decode func(*bytes.Reader) (image.Image, error)
}

// Only these are read, whatever other package registers in package image.
var formats = []format{
	{
		func(b []byte) bool { return bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")) },
		func(r *bytes.Reader) (image.Config, error) { return png.DecodeConfig(r) },
		func(r *bytes.Reader) (image.Image, error) { return png.Decode(r) },
	},
	{
		func(b []byte) bool { return bytes.HasPrefix(b, []byte("\xff\xd8\xff")) },
		func(r *bytes.Reader) (image.Config, error) { return jpeg.DecodeConfig(r) },
		func(r *bytes.Reader) (image.Image, error) { return jpeg.Decode(r) },
	},
	{
		func(b []byte) bool { return len(b) > 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP" },
		func(r *bytes.Reader) (image.Config, error) { return webp.DecodeConfig(r) },
		func(r *bytes.Reader) (image.Image, error) { return webp.Decode(r) },
	},
}

func (u Upload) format() (format, error) {
	for _, f := range formats {
		if f.magic(u.Data) {
			return f, nil
		}
	}
	return format{}, invalid("the picture must be a PNG, JPEG or WebP file")
}

func invalid(message string) error { return errx.Validation(message).WithDetail("field", "picture") }

// Validate checks the file from its header, without reading the whole image:
// a small file may describe a huge one.
func (u Upload) Validate() error {
	if len(u.Data) == 0 {
		return invalid("the picture is empty")
	}
	if len(u.Data) > MaxBytes {
		return invalid("the picture must be at most 1 MB")
	}
	f, err := u.format()
	if err != nil {
		return err
	}
	c, err := f.config(bytes.NewReader(u.Data))
	if err != nil || c.Width < 1 || c.Height < 1 {
		return invalid("the picture cannot be read")
	}
	if c.Width > MaxSide || c.Height > MaxSide {
		return invalid("the picture must be at most 2048 pixels wide and high")
	}
	return nil
}

// Square is the middle of the upload as a picture of Side pixels: a JPEG, or a
// PNG when some of it is transparent.
func (u Upload) Square() (contentType string, data []byte, err error) {
	f, err := u.format()
	if err != nil {
		return "", nil, err
	}
	src, err := f.decode(bytes.NewReader(u.Data))
	if err != nil {
		return "", nil, invalid("the picture cannot be read")
	}
	b := src.Bounds()
	side := min(b.Dx(), b.Dy())
	from := image.Rect(0, 0, side, side).Add(b.Min).Add(image.Pt((b.Dx()-side)/2, (b.Dy()-side)/2))
	dst := image.NewRGBA(image.Rect(0, 0, Side, Side))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, from, draw.Src, nil)

	var out bytes.Buffer
	if dst.Opaque() {
		contentType, err = "image/jpeg", jpeg.Encode(&out, dst, &jpeg.Options{Quality: jpegQuality})
	} else {
		contentType, err = "image/png", png.Encode(&out, dst)
	}
	if err != nil {
		return "", nil, errx.Wrap(err, "encode picture", errx.TypeInternal)
	}
	return contentType, out.Bytes(), nil
}

// VersionOf names a content.
func VersionOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:8])
}
