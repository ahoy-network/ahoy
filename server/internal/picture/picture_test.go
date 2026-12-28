package picture_test

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/picture"
)

func paint(w, h int, at func(x, y int) color.Color) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, at(x, y))
		}
	}
	return img
}

func pngOf(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func red(int, int) color.Color { return color.NRGBA{R: 255, A: 255} }

// huge is a PNG header that declares a vast image in a few bytes.
func huge() []byte {
	ihdr := append([]byte("IHDR"), 0, 0, 0xff, 0xff, 0, 0, 0xff, 0xff, 8, 6, 0, 0, 0)
	b := append([]byte("\x89PNG\r\n\x1a\n"), 0, 0, 0, 13)
	b = append(b, ihdr...)
	return binary.BigEndian.AppendUint32(b, crc32.ChecksumIEEE(ihdr))
}

func TestUploadValidate(t *testing.T) {
	var gifFile bytes.Buffer
	if err := gif.Encode(&gifFile, paint(4, 4, red), nil); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{
		"nothing":        nil,
		"an SVG":         []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`),
		"a GIF":          gifFile.Bytes(),
		"a broken PNG":   []byte("\x89PNG\r\n\x1a\nnot really"),
		"a vast PNG":     huge(),
		"too many bytes": append(pngOf(t, paint(4, 4, red)), make([]byte, picture.MaxBytes)...),
	} {
		if (picture.Upload{Data: data}).Validate() == nil {
			t.Errorf("%s must be refused", name)
		}
	}
}

func TestSquareTakesTheMiddleAndDropsTheRest(t *testing.T) {
	// Red at the sides, blue in the middle square.
	wide := paint(900, 300, func(x, _ int) color.Color {
		if x < 300 || x >= 600 {
			return color.NRGBA{R: 255, A: 255}
		}
		return color.NRGBA{B: 255, A: 255}
	})
	in := append(pngOf(t, wide), []byte("a secret after the end")...)
	up := picture.Upload{Data: in}
	if err := up.Validate(); err != nil {
		t.Fatal(err)
	}
	kind, data, err := up.Square()
	if err != nil || kind != "image/jpeg" || bytes.Contains(data, []byte("secret")) {
		t.Fatalf("square: %s %v", kind, err)
	}
	got, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil || got.Bounds().Dx() != picture.Side || got.Bounds().Dy() != picture.Side {
		t.Fatalf("size: %v %v", got, err)
	}
	for _, p := range []image.Point{{2, 2}, {128, 128}, {253, 253}} {
		if r, _, b, _ := got.At(p.X, p.Y).RGBA(); b < 0xe000 || r > 0x2000 {
			t.Errorf("at %v there should be blue: r=%x b=%x", p, r, b)
		}
	}
}

func TestSquareKeepsTransparencyAndReadsEveryFormat(t *testing.T) {
	clear := pngOf(t, paint(40, 40, func(x, _ int) color.Color { return color.NRGBA{G: 255, A: uint8(x * 6)} }))
	if kind, data, err := (picture.Upload{Data: clear}).Square(); err != nil || kind != "image/png" || len(data) == 0 {
		t.Fatalf("transparent: %s %v", kind, err)
	}
	var j bytes.Buffer
	if err := jpeg.Encode(&j, paint(40, 60, red), nil); err != nil {
		t.Fatal(err)
	}
	webp, err := base64.StdEncoding.DecodeString("UklGRiQAAABXRUJQVlA4IBgAAAAwAQCdASoBAAEAAwA0JaQAA3AA/vuUAAA=")
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"jpeg": j.Bytes(), "webp": webp} {
		up := picture.Upload{Data: data}
		if err := up.Validate(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if kind, _, err := up.Square(); err != nil || kind != "image/jpeg" {
			t.Errorf("%s: %s %v", name, kind, err)
		}
	}
}

func TestParseSubject(t *testing.T) {
	tenant, user, ws := identity.NewTenantID(), identity.NewUserID(), identity.NewWorkspaceID()
	for _, want := range []picture.Subject{picture.OfPerson(user), picture.OfAgent(ws), picture.OfTeam()} {
		if got, err := picture.ParseSubject(tenant, want.Kind, want.ID(tenant)); err != nil || got != want {
			t.Errorf("%s: %+v %v", want.Kind, got, err)
		}
	}
	if _, err := picture.ParseSubject(tenant, picture.KindTeam, identity.NewTenantID().String()); err == nil {
		t.Error("another tenant must be refused")
	}
	if _, err := picture.ParseSubject(tenant, "room", user.String()); err == nil {
		t.Error("an unknown kind must be refused")
	}
}
