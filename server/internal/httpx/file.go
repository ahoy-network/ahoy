package httpx

import (
	"cmp"
	"io"
	"mime"
	"net"
	"time"

	"github.com/gofiber/fiber/v3"
)

// File is content that someone uploaded.
type File struct {
	Name    string
	Type    string // empty unless a browser may show it
	Size    int64
	Content io.ReadCloser
}

// Headers are the ones that keep a browser from running what someone uploaded:
// it is only ever saved, or drawn by a page as an image.
func (f File) Headers() map[string]string {
	return map[string]string{
		fiber.HeaderContentType:           cmp.Or(f.Type, fiber.MIMEOctetStream),
		fiber.HeaderContentDisposition:    cmp.Or(mime.FormatMediaType("attachment", map[string]string{"filename": f.Name}), "attachment"),
		fiber.HeaderXContentTypeOptions:   "nosniff",
		fiber.HeaderContentSecurityPolicy: "default-src 'none'; sandbox",
		"Cross-Origin-Resource-Policy":    "same-origin",
	}
}

// SendFile answers with a file, for as long as the reader keeps taking it.
func SendFile(c fiber.Ctx, f File) error {
	for name, value := range f.Headers() {
		c.Set(name, value)
	}
	c.Set(fiber.HeaderCacheControl, "private, max-age=3600")
	return c.SendStream(&patient{ReadCloser: f.Content, conn: c.RequestCtx().Conn()}, int(f.Size))
}

// patient gives the reader time for each piece: the server's write timeout
// counts from the start of the response.
type patient struct {
	io.ReadCloser
	conn net.Conn
}

func (p *patient) Read(b []byte) (int, error) {
	if err := p.conn.SetWriteDeadline(time.Now().Add(streamWriteTimeout)); err != nil {
		return 0, err
	}
	return p.ReadCloser.Read(b)
}
