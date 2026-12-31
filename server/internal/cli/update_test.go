package cli_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// programName is what the program is called in what is published.
var programName = map[bool]string{true: "ahoy.exe", false: "ahoy"}[windows]

// publish serves a version of the program; damaged changes it on its way.
func publish(t *testing.T, tag, program string, damaged bool) *httptest.Server {
	t.Helper()
	var packed bytes.Buffer
	z := gzip.NewWriter(&packed)
	w := tar.NewWriter(z)
	for name, body := range map[string]string{"LICENSE": "free", programName: program} {
		if err := w.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(body))
	}
	_, _ = w.Close(), z.Close()
	name := "ahoy_" + runtime.GOOS + "_" + runtime.GOARCH + ".tar.gz"
	sum := sha256.Sum256(packed.Bytes())
	mux := http.NewServeMux()
	mux.HandleFunc("GET /latest", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", "/tag/"+tag)
		w.WriteHeader(http.StatusFound)
	})
	mux.HandleFunc("GET /download/"+tag+"/checksums.txt", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, "%064d  ahoy_plan9_mips.tar.gz\n%x  %s\n", 0, sum, name)
	})
	mux.HandleFunc("GET /download/"+tag+"/"+name, func(w http.ResponseWriter, _ *http.Request) {
		if damaged {
			_, _ = w.Write([]byte("half of "))
		}
		_, _ = w.Write(packed.Bytes())
	})
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}

// installed is a machine whose program is a file of its own, behind a link.
func installed(t *testing.T, from *httptest.Server) (m *machine, ran *[]string, link, file string) {
	t.Helper()
	m, ran = newDesk(t, "claude")
	m.Releases = from.URL
	dir := t.TempDir()
	link, file = filepath.Join(dir, "ahoy"), filepath.Join(dir, "ahoy-real")
	if err := os.WriteFile(file, []byte("old"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(file, link); err != nil {
		t.Fatal(err)
	}
	m.Exe = func() (string, error) { return link, nil }
	return m, ran, link, file
}

func TestUpdateReplacesTheProgramAndConnectsTheAgentsAgain(t *testing.T) {
	setVersion(t, "1.2.0")
	m, ran, link, file := installed(t, publish(t, "v1.2.3", "new", false))
	if said := m.run(t, 0, "update"); !strings.Contains(said, "from 1.2.0 to 1.2.3") || strings.Contains(said, "Reopen") {
		t.Errorf("it said %s", said)
	}
	if readFile(t, file) != "new" || len(*ran) != 0 {
		t.Fatalf("the program is %q, and it ran %q", readFile(t, file), *ran)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Error("the link is not a link any more")
	}
	if info, err := os.Stat(file); err != nil || !windows && info.Mode().Perm() != 0o755 {
		t.Errorf("it cannot be run: %v", info.Mode())
	}

	m.run(t, 0, "setup", "--yes")
	*ran = nil
	if said := m.run(t, 0, "update"); !strings.Contains(said, "Reopen") || !slices.Equal(*ran, []string{link + " setup --yes"}) {
		t.Errorf("it ran %q and said %s", *ran, said)
	}
}

func TestUpdateChangesNothingWithoutAWholeNewerProgram(t *testing.T) {
	setVersion(t, "1.2.0")
	for name, c := range map[string]struct {
		tag     string
		damaged bool
		code    int
		says    string
	}{
		"one to try":    {"v1.3.0-rc1", false, 1, "does not say which version"},
		"no version":    {"releases", false, 1, "does not say which version"},
		"a damaged one": {"v1.2.3", true, 1, "damaged"},
	} {
		m, _, _, file := installed(t, publish(t, c.tag, "new", c.damaged))
		if said := m.run(t, c.code, "update"); !strings.Contains(said, c.says) || readFile(t, file) != "old" {
			t.Errorf("%s: it said %s", name, said)
		}
	}
}

func TestUpdateOnlyGoesForward(t *testing.T) {
	for here, updates := range map[string]bool{
		"1.2.3": false, "1.2.4": false, "1.10.0": false, "2.0.0-rc1": false,
		"1.2.2": true, "1.1.9": true, "0.9.0": true, "1.2.3-rc1": true, "0.0.0-SNAPSHOT-abc": true,
	} {
		setVersion(t, here)
		m, _, _, file := installed(t, publish(t, "v1.2.3", "new", false))
		said := m.run(t, 0, "update")
		if got := readFile(t, file) == "new"; got != updates || got == strings.Contains(said, "is the latest") {
			t.Errorf("%s: updated %v, and said %s", here, got, said)
		}
	}
}

func TestUpdateRefusesWhatItCannotTrustOrDidNotPublish(t *testing.T) {
	m, _, _, file := installed(t, publish(t, "v1.2.3", "new", false))
	if said := m.run(t, 1, "update"); !strings.Contains(said, "built from its source") {
		t.Errorf("it said %s", said)
	}
	setVersion(t, "1.0.0")
	m.Releases = "http://releases.example.com"
	if said := m.run(t, 1, "update"); !strings.Contains(said, "not encrypted") || readFile(t, file) != "old" {
		t.Errorf("it said %s", said)
	}
}

// Homebrew deletes the folder of a version when it installs the next one, and
// Linux names the program by that folder.
func TestAProgramOfHomebrewIsLeftToHomebrew(t *testing.T) {
	onUnix(t)
	setVersion(t, "1.2.0")
	m, ran, _, _ := installed(t, publish(t, "v1.2.3", "new", false))
	prefix, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	file, link := filepath.Join(prefix, "Cellar", "ahoy", "1.2.0", "bin", "ahoy"), filepath.Join(prefix, "bin", "ahoy")
	for _, dir := range []string{filepath.Dir(file), filepath.Dir(link)} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(file, []byte("old"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(file, link); err != nil {
		t.Fatal(err)
	}
	for _, exe := range []string{file, link} {
		m.Exe = func() (string, error) { return exe, nil }
		if said := m.run(t, 1, "update"); !strings.Contains(said, "brew upgrade ahoy") || readFile(t, file) != "old" || len(*ran) != 0 {
			t.Errorf("%s: it said %s and ran %q", exe, said, *ran)
		}
		m.run(t, 0, "setup", "--yes")
		*ran = nil
		started := readFile(t, filepath.Join(m.Dir, "claude", "ahoy", ".mcp.json"))
		if !strings.Contains(started, filepath.Join(prefix, "opt", "ahoy", "bin", "ahoy")) || strings.Contains(started, "Cellar") {
			t.Errorf("%s: the agents start %s", exe, started)
		}
	}
}

func TestAProgramOfASystemPackageIsLeftToItsManager(t *testing.T) {
	onUnix(t)
	setVersion(t, "1.2.0")
	m, ran, _, _ := installed(t, publish(t, "v1.2.3", "new", false))
	there, err := os.ReadDir("/usr/bin")
	if err != nil {
		t.Fatal(err)
	}
	// Any program will do, but not a link: it may lead out of the folder.
	i := slices.IndexFunc(there, func(f os.DirEntry) bool { return f.Type().IsRegular() })
	if i < 0 {
		t.Skip("there is no program in /usr/bin")
	}
	m.Exe = func() (string, error) { return filepath.Join("/usr/bin", there[i].Name()), nil }
	if said := m.run(t, 1, "update"); !strings.Contains(said, "package manager") || len(*ran) != 0 {
		t.Errorf("it said %s and ran %q", said, *ran)
	}
}

func TestSetupWithAServerSignsInOnce(t *testing.T) {
	a := newAhoy(t)
	m, ran := newDesk(t, "claude")
	if said := m.run(t, 0, "setup", "--yes", "--server", a.URL+"/"); !strings.Contains(said, "Signed in as Ann") || strings.Contains(said, "Now sign in") {
		t.Fatalf("it said %s", said)
	}
	if len(*ran) == 0 || !strings.Contains(m.stored(t), a.URL) {
		t.Fatalf("ran %q, kept %s", *ran, m.stored(t))
	}
	if m.run(t, 0, "setup", "--yes", "--server", a.URL); len(m.opened) != 1 {
		t.Errorf("it asked again: %q", m.opened)
	}

	// Another Ahoy takes the place of this one, and says so before.
	b := newAhoy(t)
	m.In = strings.NewReader("n\n")
	if said := m.run(t, 1, "setup", "--server", b.URL); !strings.Contains(said, a.URL) || !strings.Contains(m.stored(t), a.URL) {
		t.Errorf("it said %s and kept %s", said, m.stored(t))
	}
	m.run(t, 0, "setup", "--yes", "--server", b.URL)
	if !strings.Contains(m.stored(t), b.URL) || len(a.loggedOut) != 1 {
		t.Errorf("kept %s, signed out %q", m.stored(t), a.loggedOut)
	}
}

func TestSetupWithAServerConnectsNothingWithoutSigningIn(t *testing.T) {
	a := newAhoy(t, refused(400, "access_denied"))
	m, ran := newDesk(t, "claude")
	m.run(t, 1, "setup", "--yes", "--server", a.URL)
	if len(*ran) != 0 || m.stored(t) != "" {
		t.Errorf("ran %q", *ran)
	}
	m.Exec = func(context.Context, string, ...string) error { return nil }
	m.run(t, 1, "setup", "--yes", "--server", "http://ahoy.example.com")
}
