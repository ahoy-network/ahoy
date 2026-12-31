package file

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/jpeg"
	"image/png"
	"io"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"golang.org/x/image/draw"
	"golang.org/x/image/webp"
)

const (
	// A thumbnail fills its place in a conversation, on the sharpest phones.
	thumbShort = 600  // of its shorter side
	thumbLong  = 1600 // at most, of the other
	// lightBytes is an image that is sent as it is, because a smaller one would
	// save little.
	lightBytes   = 150 << 10
	thumbQuality = 80
	// headBytes holds where a photo says how it was taken: one segment is no
	// longer, and it comes first.
	headBytes = 64 << 10
)

// Thumbnail is a small copy of an image.
type Thumbnail struct {
	Type string
	Data []byte
}

// HasThumbnail reports whether a smaller copy is worth making. A GIF may move,
// so it has none.
func (i Info) HasThumbnail() bool {
	return i.Size > lightBytes && (i.Type == "image/jpeg" || i.Type == "image/png" || i.Type == "image/webp")
}

// Shrink makes the thumbnail of an image. The whole image is held in memory
// meanwhile, which Look limits.
func (i Info) Shrink(content io.ReadSeeker) (Thumbnail, error) {
	unreadable := errx.Validation("the image cannot be read")
	turn := 1
	var src image.Image
	var err error
	switch i.Type {
	case "image/jpeg":
		turn = orientation(content)
		if _, err = content.Seek(0, io.SeekStart); err == nil {
			src, err = jpeg.Decode(content)
		}
	case "image/png":
		src, err = png.Decode(content)
	case "image/webp":
		src, err = webp.Decode(content)
	default:
		return Thumbnail{}, unreadable
	}
	if err != nil {
		return Thumbnail{}, unreadable
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	if w < 1 || h < 1 {
		return Thumbnail{}, unreadable
	}
	scale := min(1, thumbShort/float64(min(w, h)), thumbLong/float64(max(w, h)))
	dst := image.NewRGBA(image.Rect(0, 0, max(1, int(float64(w)*scale)), max(1, int(float64(h)*scale))))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	dst = turned(dst, turn)

	var out bytes.Buffer
	kind := "image/jpeg"
	if dst.Opaque() {
		err = jpeg.Encode(&out, dst, &jpeg.Options{Quality: thumbQuality})
	} else {
		kind, err = "image/png", png.Encode(&out, dst)
	}
	return Thumbnail{Type: kind, Data: out.Bytes()}, errx.Wrap(err, "encode thumbnail", errx.TypeInternal)
}

// TypeOfThumbnail tells from its first bytes which of the two a stored one is.
func TypeOfThumbnail(head []byte) string {
	if bytes.HasPrefix(head, []byte("\x89PNG")) {
		return "image/png"
	}
	return "image/jpeg"
}

// orientation is how a camera was held, from 1 to 8 as Exif says it, or 1. A
// browser turns a photo by it, and a thumbnail does not carry it.
func orientation(content io.Reader) int {
	head := make([]byte, headBytes)
	n, _ := io.ReadFull(content, head)
	head = head[:n]
	for at := 2; at+4 <= len(head) && head[at] == 0xff && head[at+1] != 0xda; {
		size := int(binary.BigEndian.Uint16(head[at+2:]))
		if size < 2 {
			break
		}
		body := head[at+4 : max(at+4, min(len(head), at+2+size))]
		if tiff, ok := bytes.CutPrefix(body, []byte("Exif\x00\x00")); ok && head[at+1] == 0xe1 {
			return orientationIn(tiff)
		}
		at += 2 + size
	}
	return 1
}

func orientationIn(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var order binary.ByteOrder = binary.BigEndian
	if tiff[0] == 'I' {
		order = binary.LittleEndian
	}
	at := int64(order.Uint32(tiff[4:]))
	if at+2 > int64(len(tiff)) {
		return 1
	}
	entries := tiff[at+2:]
	for range order.Uint16(tiff[at:]) {
		if len(entries) < 12 {
			break
		}
		if order.Uint16(entries) == 0x0112 {
			if v := int(order.Uint16(entries[8:])); v >= 1 && v <= 8 {
				return v
			}
			break
		}
		entries = entries[12:]
	}
	return 1
}

// turned puts an image upright.
func turned(src *image.RGBA, turn int) *image.RGBA {
	if turn == 1 {
		return src
	}
	w, h := src.Rect.Dx(), src.Rect.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	if turn >= 5 {
		dst = image.NewRGBA(image.Rect(0, 0, h, w))
	}
	for y := range h {
		for x := range w {
			to := image.Pt(x, y)
			switch turn {
			case 2:
				to = image.Pt(w-1-x, y)
			case 3:
				to = image.Pt(w-1-x, h-1-y)
			case 4:
				to = image.Pt(x, h-1-y)
			case 5:
				to = image.Pt(y, x)
			case 6:
				to = image.Pt(h-1-y, x)
			case 7:
				to = image.Pt(h-1-y, w-1-x)
			case 8:
				to = image.Pt(y, w-1-x)
			}
			dst.SetRGBA(to.X, to.Y, src.RGBAAt(x, y))
		}
	}
	return dst
}
