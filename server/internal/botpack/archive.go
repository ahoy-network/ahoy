package botpack

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"io"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/setting"
)

// What every package has.
const (
	ManifestFile = "bot.yaml"
	DockerFile   = "Dockerfile"
	// ConnectorFile takes the place of ManifestFile in the package of a connector.
	ConnectorFile = "connector.yaml"
)

// Limits of a package.
const (
	MaxBytes         = 20 << 20  // of the zip
	MaxUnpackedBytes = 200 << 20 // of everything in it
	MaxFiles         = 5000
	maxControlBytes  = 64 << 10 // of bot.yaml and of the Dockerfile
)

func refused(why string) error {
	return errx.Validation(why).WithDetail("field", "package")
}

// insideOf reports whether name is a file under the folder it is relative to.
func insideOf(name string) bool {
	return fs.ValidPath(name) && name != "." && !strings.Contains(name, `\`)
}

// Entries returns the files of a package by their path in it. They may all be
// in one folder, which is how most programs make a zip of a folder.
func Entries(content []byte) (map[string]*zip.File, error) {
	if len(content) > MaxBytes {
		return nil, refused("the package is larger than 20 MB")
	}
	z, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return nil, refused("the package must be a zip")
	}
	if len(z.File) > MaxFiles {
		return nil, refused("the package has more than 5000 files")
	}
	files, unpacked := map[string]*zip.File{}, uint64(0)
	for _, f := range z.File {
		name := strings.TrimSuffix(f.Name, "/")
		if strings.HasPrefix(name, "__MACOSX/") || name == "__MACOSX" || path.Base(name) == ".DS_Store" {
			continue
		}
		// Whoever unpacks it writes only where it should.
		if !insideOf(name) || strings.ContainsAny(name, "\x00\r\n") {
			return nil, refused("the package has a file outside of its folder")
		}
		if f.Mode().IsDir() || strings.HasSuffix(f.Name, "/") {
			continue
		}
		if !f.Mode().IsRegular() {
			return nil, refused("the package has a link, which is not allowed: " + name)
		}
		if f.Flags&1 != 0 {
			return nil, refused("the package has a password")
		}
		if files[name] != nil {
			return nil, refused("the package has the same file twice: " + name)
		}
		if unpacked += f.UncompressedSize64; f.UncompressedSize64 > MaxUnpackedBytes || unpacked > MaxUnpackedBytes {
			return nil, refused("the package has more than 200 MB once unpacked")
		}
		files[name] = f
	}
	return rooted(files), nil
}

// rooted takes away the one folder that has everything, if that is where the
// package is.
func rooted(files map[string]*zip.File) map[string]*zip.File {
	if files[ManifestFile] != nil || files[ConnectorFile] != nil {
		return files
	}
	folder := ""
	for name := range files {
		first, _, below := strings.Cut(name, "/")
		if !below || folder != "" && first != folder {
			return files
		}
		folder = first
	}
	out := make(map[string]*zip.File, len(files))
	for name, f := range files {
		out[strings.TrimPrefix(name, folder+"/")] = f
	}
	return out
}

// contentOf reads a file of at most limit bytes. It says false when it has more.
func contentOf(f *zip.File, limit int64) ([]byte, bool, error) {
	broken := refused("the package is damaged: " + f.Name + " cannot be read")
	in, err := f.Open()
	if err != nil {
		return nil, false, broken
	}
	defer func() { _ = in.Close() }()
	raw, err := io.ReadAll(io.LimitReader(in, limit+1))
	if err != nil {
		return nil, false, broken
	}
	return raw, int64(len(raw)) <= limit, nil
}

// Unpack writes the files of a package as a tar. Its folder is the root, and
// nothing in it names a place outside.
func Unpack(content []byte, to io.Writer) error {
	files, err := Entries(content)
	if err != nil {
		return err
	}
	out := tar.NewWriter(to)
	for _, name := range slices.Sorted(maps.Keys(files)) {
		f := files[name]
		// Whoever made the zip may read what is private to them; the bot runs as
		// someone else.
		mode := int64(f.Mode().Perm() | 0o444)
		if mode&0o100 != 0 {
			mode |= 0o111
		}
		size := int64(f.UncompressedSize64) // Entries limits it
		if err := out.WriteHeader(&tar.Header{Name: name, Mode: mode, Size: size, ModTime: f.Modified}); err != nil {
			return err
		}
		in, err := f.Open()
		if err != nil {
			return err
		}
		// One that has more than it says is cut by the tar, which fails.
		_, err = io.Copy(out, in)
		_ = in.Close()
		if err != nil {
			return err
		}
	}
	return out.Close()
}

// ManifestOf returns the manifest of a package as it was written.
func ManifestOf(content []byte) (string, error) {
	files, err := Entries(content)
	if err != nil {
		return "", err
	}
	f := files[ManifestFile]
	if f == nil {
		f = files[ConnectorFile]
	}
	if f == nil {
		return "", NotFound()
	}
	raw, _, err := contentOf(f, maxControlBytes)
	return string(raw), err
}

// Read returns what a package declares, or what is wrong with it.
func Read(content []byte) (Manifest, error) {
	files, err := Entries(content)
	if err != nil {
		return Manifest{}, err
	}
	kind := KindBot
	switch bot, connector := files[ManifestFile] != nil, files[ConnectorFile] != nil; {
	case bot && connector:
		return Manifest{}, refused("the package has a " + ManifestFile + " and a " + ConnectorFile + ": leave the one of what it is")
	case connector:
		kind = KindConnector
	case !bot:
		return Manifest{}, refused("the package needs a " + ManifestFile + " in its folder, or a " + ConnectorFile + " if it is a connector")
	}
	control := map[string][]byte{}
	for _, name := range []string{fileOf(kind), DockerFile} {
		f := files[name]
		if f == nil {
			return Manifest{}, refused("the package needs a " + name + " in its folder")
		}
		raw, fits, err := contentOf(f, maxControlBytes)
		if err != nil {
			return Manifest{}, err
		}
		if !fits || len(bytes.TrimSpace(raw)) == 0 {
			return Manifest{}, refused(name + " must have something in it, and at most 64 KB")
		}
		control[name] = raw
	}
	return parseManifest(kind, control[fileOf(kind)], func(name string) (string, bool, error) {
		f := files[name]
		if f == nil {
			return "", false, nil
		}
		raw, _, err := contentOf(f, setting.MaxTextBytes) // one byte more, if there is, does not pass Check
		return string(raw), true, err
	})
}
