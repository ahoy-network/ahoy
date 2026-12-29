package cli

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	// releases is where the versions of this program are published.
	releases = "https://github.com/ahoy-network/ahoy/releases"
	// maxProgram is the largest download, and the largest program in one.
	maxProgram = 100 << 20
	// downloadTime is how long one download may take.
	downloadTime = 10 * time.Minute
)

// versionTag is a published version. One to try, such as v1.2.0-rc1, is never
// the latest.
var versionTag = regexp.MustCompile(`^v(\d{1,9})\.(\d{1,9})\.(\d{1,9})$`)

// update replaces this program with the latest published one, and connects the
// agents again: part of what wakes them is in the files setup writes.
func (c *CLI) update(ctx context.Context, args []string) error {
	if err := c.parse("update", args, noFlags); err != nil {
		return err
	}
	if Version == "dev" {
		return errors.New("this ahoy was built from its source, so it is not updated; to use the published one, run the command that Ahoy shows in Me, Machines, Connect this computer")
	}
	exe, homebrew, err := c.self()
	if err != nil {
		return err
	}
	if homebrew {
		return errors.New("this ahoy was installed by Homebrew; to update it, run `brew upgrade ahoy` and then `ahoy setup`")
	}
	if _, err := serverURL(c.Releases); err != nil {
		return err // whoever is in the middle could change the program and its checksum
	}
	file, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return err
	}
	if filepath.Dir(file) == "/usr/bin" { // only packages write there
		return errors.New("this ahoy was installed as a package of the system; to update it, use its package manager (on Debian and Ubuntu, `sudo apt update` and `sudo apt install ahoy`) and then run `ahoy setup`")
	}
	tag, err := c.latest(ctx)
	if err != nil {
		return err
	}
	if !newer(tag, "v"+Version) {
		c.say("ahoy %s is the latest version.\n", Version)
		return nil
	}
	program, err := c.program(ctx, tag)
	if err != nil {
		return err
	}
	if err := replace(file, program, 0o755); errors.Is(err, fs.ErrPermission) {
		return fmt.Errorf("%s cannot be changed by this user; update it the way it was installed", file)
	} else if err != nil {
		return err
	}
	c.say("ahoy went from %s to %s.\n", Version, strings.TrimPrefix(tag, "v"))
	if _, chosen := c.settings(); !chosen {
		return nil // setup never ran here
	}
	if err := c.Exec(ctx, exe, "setup", "--yes"); err != nil {
		return fmt.Errorf("the agents are not connected to the new version; run `ahoy setup`: %w", err)
	}
	c.say("Reopen your chats to use it.\n")
	return nil
}

// newer reports whether a published version comes after the one here, which may
// be one to try: that one comes before the version it announces.
func newer(tag, here string) bool {
	number, trial, _ := strings.Cut(here, "-")
	a, b := versionTag.FindStringSubmatch(tag), versionTag.FindStringSubmatch(number)
	if a == nil || b == nil {
		return a != nil
	}
	for i := 1; i < len(a); i++ {
		x, _ := strconv.Atoi(a[i])
		y, _ := strconv.Atoi(b[i])
		if x != y {
			return x > y
		}
	}
	return trial != ""
}

// latest returns the tag of the latest version, which is where its page leads.
func (c *CLI) latest(ctx context.Context) (string, error) {
	hc := *c.HTTP
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := c.get(ctx, &hc, c.Releases+"/latest")
	if err != nil {
		return "", err
	}
	_ = res.Body.Close()
	if tag := path.Base(res.Header.Get("Location")); versionTag.MatchString(tag) {
		return tag, nil
	}
	return "", fmt.Errorf("%s does not say which version is the latest", c.Releases)
}

// program downloads this program for this machine and checks it is whole.
func (c *CLI) program(ctx context.Context, tag string) ([]byte, error) {
	name := "ahoy_" + runtime.GOOS + "_" + runtime.GOARCH + ".tar.gz"
	sums, err := c.download(ctx, tag, "checksums.txt")
	if err != nil {
		return nil, err
	}
	want := ""
	for line := range strings.Lines(string(sums)) {
		if f := strings.Fields(line); len(f) == 2 && f[1] == name {
			want = f[0]
		}
	}
	if want == "" {
		return nil, fmt.Errorf("version %s is not published for %s/%s", tag, runtime.GOOS, runtime.GOARCH)
	}
	packed, err := c.download(ctx, tag, name)
	if err != nil {
		return nil, err
	}
	if got := sha256.Sum256(packed); hex.EncodeToString(got[:]) != want {
		return nil, errors.New("the download is damaged; nothing was changed")
	}
	return unpack(packed)
}

func (c *CLI) download(ctx context.Context, tag, name string) ([]byte, error) {
	hc := *c.HTTP
	hc.Timeout = downloadTime
	from := c.Releases + "/download/" + tag + "/" + name
	res, err := c.get(ctx, &hc, from)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s cannot be downloaded (%d)", from, res.StatusCode)
	}
	return atMost(res.Body)
}

func (c *CLI) get(ctx context.Context, hc *http.Client, from string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, from, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "ahoy/"+Version)
	return hc.Do(req)
}

// unpack returns the program in a .tar.gz.
func unpack(packed []byte) ([]byte, error) {
	z, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		return nil, err
	}
	for t := tar.NewReader(z); ; {
		h, err := t.Next()
		if errors.Is(err, io.EOF) {
			return nil, errors.New("the download does not have the program")
		}
		if err != nil {
			return nil, err
		}
		if h.Name == "ahoy" && h.Typeflag == tar.TypeReg {
			return atMost(t)
		}
	}
}

func atMost(r io.Reader) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(r, maxProgram+1))
	if err == nil && len(raw) > maxProgram {
		err = errors.New("the download is too large")
	}
	return raw, err
}
