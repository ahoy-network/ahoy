package file

import (
	"bufio"
	"bytes"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"

	"golang.org/x/image/webp"
)

// maxPixels is the largest image shown in a conversation: a small file may
// describe a huge one, which the browser of every reader would have to decode.
const maxPixels = 50_000_000

var images = []struct {
	contentType string
	magic       func([]byte) bool
	config      func(io.Reader) (image.Config, error)
}{
	{"image/png", func(b []byte) bool { return bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")) }, png.DecodeConfig},
	{"image/jpeg", func(b []byte) bool { return bytes.HasPrefix(b, []byte("\xff\xd8\xff")) }, jpeg.DecodeConfig},
	{"image/gif", func(b []byte) bool { return bytes.HasPrefix(b, []byte("GIF8")) }, gif.DecodeConfig},
	{"image/webp", func(b []byte) bool { return len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP" }, webp.DecodeConfig},
}

// Look says what kind of image the content is, by its content and not its name.
// Anything else, or an image too large to show, leaves f as it is.
func (f File) Look(content io.Reader) File {
	in := bufio.NewReaderSize(content, headBytes)
	head, _ := in.Peek(headBytes)
	for _, x := range images {
		if !x.magic(head) {
			continue
		}
		// Before reading on, which writes over head.
		sideways := x.contentType == "image/jpeg" && orientation(bytes.NewReader(head)) > 4
		c, err := x.config(in)
		if err == nil && c.Width > 0 && c.Height > 0 && c.Width <= maxPixels/c.Height {
			f.Type, f.Width, f.Height = x.contentType, c.Width, c.Height
			if sideways {
				f.Width, f.Height = c.Height, c.Width
			}
		}
		break
	}
	return f
}
