package file_test

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/file"
)

// photo is 1200 by 800 as it is stored, with its left half red, and says that
// the camera was held some way.
func photo(t *testing.T, turn uint16) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 1200, 800))
	for y := range 800 {
		for x := range 1200 {
			c := color.RGBA{B: 255, A: 255}
			if x < 600 {
				c = color.RGBA{R: 255, A: 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, nil); err != nil {
		t.Fatal(err)
	}
	exif := []byte("Exif\x00\x00MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01")
	exif = binary.BigEndian.AppendUint16(exif, turn)
	exif = append(exif, 0, 0, 0, 0, 0, 0)
	segment := binary.BigEndian.AppendUint16([]byte{0xff, 0xe1}, uint16(len(exif)+2))
	return append(append(append([]byte{0xff, 0xd8}, segment...), exif...), out.Bytes()[2:]...)
}

func TestShrink(t *testing.T) {
	for turn, want := range map[uint16]struct {
		size image.Point
		red  image.Point // somewhere in the half that is red
	}{
		0: {image.Pt(900, 600), image.Pt(100, 300)}, // not a way to hold it
		1: {image.Pt(900, 600), image.Pt(100, 300)},
		2: {image.Pt(900, 600), image.Pt(800, 300)},
		3: {image.Pt(900, 600), image.Pt(800, 300)},
		4: {image.Pt(900, 600), image.Pt(100, 300)},
		5: {image.Pt(600, 900), image.Pt(300, 100)},
		6: {image.Pt(600, 900), image.Pt(300, 100)},
		7: {image.Pt(600, 900), image.Pt(300, 800)},
		8: {image.Pt(600, 900), image.Pt(300, 800)},
	} {
		small, err := file.Info{Type: "image/jpeg"}.Shrink(bytes.NewReader(photo(t, turn)))
		if err != nil || small.Type != "image/jpeg" || file.TypeOfThumbnail(small.Data) != small.Type {
			t.Fatalf("held as %d: %q %v", turn, small.Type, err)
		}
		got, err := jpeg.Decode(bytes.NewReader(small.Data))
		if err != nil {
			t.Fatal(err)
		}
		r, _, b, _ := got.At(want.red.X, want.red.Y).RGBA()
		if got.Bounds().Size() != want.size || r < b {
			t.Errorf("held as %d: %v, red %d and blue %d", turn, got.Bounds().Size(), r, b)
		}
	}
}

func TestShrinkKeepsWhatIsTransparent(t *testing.T) {
	var in bytes.Buffer
	if err := png.Encode(&in, image.NewNRGBA(image.Rect(0, 0, 300, 6000))); err != nil {
		t.Fatal(err)
	}
	small, err := file.Info{Type: "image/png"}.Shrink(bytes.NewReader(in.Bytes()))
	if err != nil || small.Type != "image/png" || file.TypeOfThumbnail(small.Data) != small.Type {
		t.Fatalf("%q %v", small.Type, err)
	}
	c, err := png.DecodeConfig(bytes.NewReader(small.Data))
	if err != nil || c.Width != 80 || c.Height != 1600 {
		t.Fatalf("%dx%d %v", c.Width, c.Height, err)
	}
}

func TestShrinkRefusesWhatIsNoImage(t *testing.T) {
	whole := photo(t, 6)
	for name, data := range map[string][]byte{
		"empty": nil, "text": []byte("hello"), "cut": whole[:200], "cut in what the camera says": whole[:20],
	} {
		if _, err := (file.Info{Type: "image/jpeg"}).Shrink(bytes.NewReader(data)); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

func TestHasThumbnail(t *testing.T) {
	for _, c := range []struct {
		info file.Info
		want bool
	}{
		{file.Info{Type: "image/jpeg", Size: 1 << 20}, true},
		{file.Info{Type: "image/webp", Size: 1 << 20}, true},
		{file.Info{Type: "image/jpeg", Size: 1 << 10}, false},
		{file.Info{Type: "image/gif", Size: 1 << 20}, false},
		{file.Info{Size: 1 << 20}, false},
	} {
		if got := c.info.HasThumbnail(); got != c.want {
			t.Errorf("%+v: %v", c.info, got)
		}
	}
}

func TestLookSeesHowThePhotoIsHeld(t *testing.T) {
	for turn, want := range map[uint16]image.Point{1: image.Pt(1200, 800), 3: image.Pt(1200, 800), 6: image.Pt(800, 1200), 8: image.Pt(800, 1200)} {
		f := file.File{}.Look(bytes.NewReader(photo(t, turn)))
		if f.Type != "image/jpeg" || image.Pt(f.Width, f.Height) != want {
			t.Errorf("held as %d: %q %dx%d", turn, f.Type, f.Width, f.Height)
		}
	}
}

func TestLookSeesHowALongPhotoIsHeld(t *testing.T) {
	data := photo(t, 6)
	end := 4 + int(binary.BigEndian.Uint16(data[4:])) // of what the camera says
	more := append([]byte{0xff, 0xe2, 0xff, 0xff}, make([]byte, 0xffff-2)...)
	data = append(append(append([]byte{}, data[:end]...), append(more, more...)...), data[end:]...)
	if f := (file.File{}).Look(bytes.NewReader(data)); f.Width != 800 || f.Height != 1200 {
		t.Fatalf("%dx%d", f.Width, f.Height)
	}
}
