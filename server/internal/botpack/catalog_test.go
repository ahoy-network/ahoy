package botpack_test

import (
	"archive/zip"
	"bytes"
	"flag"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/botpack"
)

var update = flag.Bool("update", false, "make the zips of the catalog again")

const connectors = "../../../connectors"

// filesOf returns what is in a folder, without what is hidden.
func filesOf(t *testing.T, folder string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := fs.WalkDir(os.DirFS(folder), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if strings.HasPrefix(path.Base(name), ".") && name != "." {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		raw, err := os.ReadFile(filepath.Join(folder, name))
		out[name] = string(raw)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	entries := make([]entry, 0, len(files))
	for _, name := range slices.Sorted(maps.Keys(files)) {
		entries = append(entries, entry{name: name, body: files[name]})
	}
	return packed(t, entries...)
}

func TestTheCatalogIsWhatIsInItsFolders(t *testing.T) {
	folders, err := os.ReadDir(connectors)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, f := range folders {
		if !f.IsDir() {
			continue
		}
		ids = append(ids, f.Name())
		want := filesOf(t, filepath.Join(connectors, f.Name()))
		at := filepath.Join("catalog", f.Name()+".zip")
		if *update {
			if err := os.WriteFile(at, zipOf(t, want), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		raw, err := os.ReadFile(at)
		if err != nil {
			t.Fatal(err)
		}
		z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, f := range z.File {
			in, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			body, err := io.ReadAll(in)
			if err != nil {
				t.Fatal(err)
			}
			got[f.Name] = string(body)
		}
		if !maps.Equal(got, want) {
			t.Errorf("%s is behind connectors/%s: run `go test ./internal/botpack -run Catalog -update`", at, f.Name())
		}
	}
	if *update {
		return // what is embedded is from before
	}
	var known []string
	for _, k := range botpack.Catalog() {
		known = append(known, k.ID)
		if k.Manifest.Kind != botpack.KindConnector || k.Manifest.About == "" {
			t.Errorf("%s: got %+v", k.ID, k.Manifest)
		}
	}
	slices.Sort(known)
	if !slices.Equal(known, ids) {
		t.Errorf("the catalog has %v, and connectors/ has %v", known, ids)
	}
	if _, err := botpack.KnownBy("nothing"); err == nil {
		t.Error("it found one that is not there")
	}
}
