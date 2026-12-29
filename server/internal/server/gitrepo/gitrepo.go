// Package gitrepo serves a few files as a git repository to read, over the smart
// HTTP protocol, so that a program that installs from git can take them from this
// server. The repository has one commit without a parent: other files are another
// commit, and the same files are the same one in every replica.
package gitrepo

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"crypto/sha1" // git names its objects with it
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

const (
	branch = "refs/heads/main"
	// author signs the commit, always at the same time: the content alone names it.
	author = "Ahoy <ahoy@localhost> 0 +0000"
	// maxRequest is the longest question read. Whoever clones sends a few lines.
	maxRequest = 1 << 20
)

// Types of the objects in a pack.
const (
	typeCommit = 1
	typeTree   = 2
	typeBlob   = 3
)

var typeNames = map[byte]string{typeCommit: "commit", typeTree: "tree", typeBlob: "blob"}

// Repo is a repository that never changes.
type Repo struct {
	head string
	pack []byte
}

// New builds the repository with those files, by their path.
func New(files map[string][]byte) (*Repo, error) {
	b := &builder{seen: map[string]bool{}}
	root, err := b.tree(files)
	if err != nil {
		return nil, err
	}
	commit := fmt.Sprintf("tree %s\nauthor %s\ncommitter %s\n\nPlugins of Ahoy\n", hex.EncodeToString(root), author, author)
	head, err := b.add(typeCommit, []byte(commit))
	if err != nil {
		return nil, err
	}
	pack := binary.BigEndian.AppendUint32([]byte("PACK\x00\x00\x00\x02"), b.count)
	pack = append(pack, b.objects.Bytes()...)
	sum := sha1.Sum(pack)
	return &Repo{head: hex.EncodeToString(head), pack: append(pack, sum[:]...)}, nil
}

// Head is the name of the commit.
func (r *Repo) Head() string { return r.head }

type builder struct {
	objects bytes.Buffer
	count   uint32
	seen    map[string]bool
}

// add puts an object in the pack, once, and returns its name.
func (b *builder) add(kind byte, content []byte) ([]byte, error) {
	h := sha1.New()
	_, _ = fmt.Fprintf(h, "%s %d\x00", typeNames[kind], len(content))
	_, _ = h.Write(content)
	name := h.Sum(nil)
	if b.seen[string(name)] {
		return name, nil
	}
	b.seen[string(name)] = true
	b.count++
	size := len(content)
	c := kind<<4 | byte(size&0x0f)
	for size >>= 4; size > 0; size >>= 7 {
		b.objects.WriteByte(c | 0x80)
		c = byte(size & 0x7f)
	}
	b.objects.WriteByte(c)
	z := zlib.NewWriter(&b.objects)
	if _, err := z.Write(content); err != nil {
		return nil, err
	}
	return name, z.Close()
}

// tree adds a folder with everything in it.
func (b *builder) tree(files map[string][]byte) ([]byte, error) {
	type entry struct {
		name, mode string
		object     []byte
	}
	var entries []entry
	folders := map[string]map[string][]byte{}
	for path, content := range files {
		folder, rest, inside := strings.Cut(path, "/")
		if folder == "" || (inside && rest == "") {
			return nil, fmt.Errorf("gitrepo: %q is not the path of a file", path)
		}
		if inside {
			if folders[folder] == nil {
				folders[folder] = map[string][]byte{}
			}
			folders[folder][rest] = content
			continue
		}
		object, err := b.add(typeBlob, content)
		if err != nil {
			return nil, err
		}
		entries = append(entries, entry{path, "100644", object})
	}
	for name, inside := range folders {
		object, err := b.tree(inside)
		if err != nil {
			return nil, err
		}
		entries = append(entries, entry{name, "40000", object})
	}
	// Git orders a folder as if its name ended in a slash.
	key := func(e entry) string {
		if e.mode == "40000" {
			return e.name + "/"
		}
		return e.name
	}
	slices.SortFunc(entries, func(x, y entry) int { return strings.Compare(key(x), key(y)) })
	var out bytes.Buffer
	for _, e := range entries {
		out.WriteString(e.mode + " " + e.name + "\x00")
		out.Write(e.object)
	}
	return b.add(typeTree, out.Bytes())
}

// ServeHTTP answers the two requests of a clone, wherever it is mounted.
func (r *Repo) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Cache-Control", "no-cache")
	switch {
	case strings.HasSuffix(req.URL.Path, "/info/refs") && req.Method == http.MethodGet:
		if req.URL.Query().Get("service") != "git-upload-pack" {
			http.Error(w, "this repository is only to read, with git over smart HTTP", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/x-git-upload-pack-advertisement")
		_, _ = io.WriteString(w, line("# service=git-upload-pack\n")+flush+
			line(r.head+" HEAD\x00shallow symref=HEAD:"+branch+" object-format=sha1 agent=ahoy\n")+line(r.head+" "+branch+"\n")+flush)
	case strings.HasSuffix(req.URL.Path, "/git-upload-pack") && req.Method == http.MethodPost:
		r.upload(w, req)
	default:
		http.NotFound(w, req)
	}
}

// upload answers what a client wants. There is one commit to have: whoever asks
// gets all of it. It is nobody's child, so no depth cuts anything off.
func (r *Repo) upload(w http.ResponseWriter, req *http.Request) {
	in, err := asked(w, req)
	if err != nil {
		http.Error(w, "this is not what git asks", http.StatusBadRequest)
		return
	}
	deepen, done := false, false
	for _, l := range in {
		word, rest, _ := strings.Cut(l, " ")
		switch word {
		case "want":
			if want, _, _ := strings.Cut(rest, " "); want != r.head {
				w.Header().Set("Content-Type", "application/x-git-upload-pack-result")
				_, _ = io.WriteString(w, line("ERR the plugins changed meanwhile; try again\n"))
				return
			}
		case "deepen", "deepen-since", "deepen-not":
			deepen = true
		case "done":
			done = true
		}
	}
	w.Header().Set("Content-Type", "application/x-git-upload-pack-result")
	if deepen {
		_, _ = io.WriteString(w, flush)
		if !done {
			return
		}
	}
	_, _ = io.WriteString(w, line("NAK\n"))
	if done {
		_, _ = w.Write(r.pack)
	}
}

const flush = "0000"

// line is one in the format of git: its length goes before.
func line(s string) string { return fmt.Sprintf("%04x%s", len(s)+4, s) }

// asked reads the lines of a request.
func asked(w http.ResponseWriter, req *http.Request) ([]string, error) {
	var body io.Reader = http.MaxBytesReader(w, req.Body, maxRequest)
	if req.Header.Get("Content-Encoding") == "gzip" {
		z, err := gzip.NewReader(body)
		if err != nil {
			return nil, err
		}
		body = io.LimitReader(z, maxRequest)
	}
	in := bufio.NewReader(body)
	var out []string
	for {
		size := make([]byte, 4)
		if _, err := io.ReadFull(in, size); errors.Is(err, io.EOF) {
			return out, nil
		} else if err != nil {
			return nil, err
		}
		n, err := strconv.ParseUint(string(size), 16, 16)
		if err != nil {
			return nil, err
		}
		if n == 0 {
			continue
		}
		if n < 4 {
			return nil, errors.New("gitrepo: a line of no length")
		}
		text := make([]byte, n-4)
		if _, err := io.ReadFull(in, text); err != nil {
			return nil, err
		}
		out = append(out, strings.TrimSuffix(string(text), "\n"))
	}
}
