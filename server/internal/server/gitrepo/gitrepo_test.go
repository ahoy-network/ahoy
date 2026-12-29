package gitrepo_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/server/gitrepo"
)

func build(t *testing.T, files map[string]string) *gitrepo.Repo {
	t.Helper()
	in := map[string][]byte{}
	for path, content := range files {
		in[path] = []byte(content)
	}
	r, err := gitrepo.New(in)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func git(t *testing.T, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestGitClonesIt(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	files := map[string]string{
		"a.json": "{}\n", "a/z.txt": "deep", "a/b/c.txt": strings.Repeat("long enough to need more than one byte of size ", 200),
		"a.b/same.txt": "deep", "empty": "",
	}
	repo := build(t, files)
	mux := http.NewServeMux()
	mux.Handle("/plugins.git/", repo)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	url := srv.URL + "/plugins.git"

	for name, args := range map[string][]string{"whole": nil, "shallow": {"--depth", "1"}, "one branch": {"--depth", "1", "--branch", "main", "--single-branch"}} {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "clone")
			git(t, append(append([]string{"clone"}, args...), url, dir)...)
			git(t, "-C", dir, "fsck", "--strict")
			if got := git(t, "-C", dir, "rev-parse", "HEAD"); got != repo.Head() {
				t.Fatalf("at %s, want %s", got, repo.Head())
			}
			for path, want := range files {
				got, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(path)))
				if err != nil || string(got) != want {
					t.Fatalf("%s: %q %v", path, got, err)
				}
			}
			git(t, "-C", dir, "fetch") // nothing new
		})
	}
}

func TestAChangeReachesWhoeverFetches(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	var now atomic.Pointer[gitrepo.Repo]
	now.Store(build(t, map[string]string{"x": "one"}))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { now.Load().ServeHTTP(w, r) }))
	t.Cleanup(srv.Close)
	dir := filepath.Join(t.TempDir(), "clone")
	git(t, "clone", srv.URL, dir)
	now.Store(build(t, map[string]string{"x": "two"}))
	git(t, "-C", dir, "fetch", "origin")
	git(t, "-C", dir, "reset", "--hard", "origin/main")
	if got, err := os.ReadFile(filepath.Join(dir, "x")); err != nil || string(got) != "two" {
		t.Fatalf("%q %v", got, err)
	}
}

func TestTheSameFilesAreTheSameCommit(t *testing.T) {
	files := map[string]string{"b/1": "x", "a": "y", "b/2": "z"}
	if one, two := build(t, files), build(t, files); one.Head() != two.Head() {
		t.Fatal("two replicas would serve different commits")
	}
}

func TestItRefusesWhatIsNotAClone(t *testing.T) {
	repo := build(t, map[string]string{"x": "one"})
	for _, c := range []struct {
		method, path, body string
		want               int
	}{
		{"GET", "/p.git/info/refs", "", 403},
		{"GET", "/p.git/info/refs?service=git-receive-pack", "", 403},
		{"POST", "/p.git/git-receive-pack", "", 404},
		{"GET", "/p.git/HEAD", "", 404},
		{"POST", "/p.git/git-upload-pack", "zzzz", 400},
		{"POST", "/p.git/git-upload-pack", "0002", 400},
		{"POST", "/p.git/git-upload-pack", "00ffshort", 400},
	} {
		w := httptest.NewRecorder()
		repo.ServeHTTP(w, httptest.NewRequest(c.method, c.path, strings.NewReader(c.body)))
		if w.Code != c.want {
			t.Errorf("%s %s %q: %d, want %d", c.method, c.path, c.body, w.Code, c.want)
		}
	}
}

func TestItTakesOnlyFiles(t *testing.T) {
	for _, path := range []string{"", "/x", "a/", "a//b"} {
		if _, err := gitrepo.New(map[string][]byte{path: nil}); err == nil {
			t.Errorf("%q was taken", path)
		}
	}
}
