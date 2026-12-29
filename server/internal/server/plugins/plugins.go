// Package plugins holds the plugins that connect Claude Code and Codex to this
// server without the ahoy program. Both install plugins from a git repository,
// so this server is one, with its own address already in the files.
package plugins

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"

	"github.com/ahoy-network/ahoy/server/internal/server/gitrepo"
)

//go:embed all:files
var files embed.FS

const (
	root = "files"
	// placeholder is where the address of the server goes.
	placeholder = "@SERVER@"
	// version is where what names these files goes. Codex keeps a plugin by its
	// version, so other files need another one.
	version = "@VERSION@"
)

// Files returns the files of the plugins for the server at that address.
func Files(publicURL string) (map[string][]byte, error) {
	publicURL = strings.TrimRight(publicURL, "/")
	quoted, err := json.Marshal(publicURL)
	if err != nil {
		return nil, err
	}
	inJSON := string(quoted[1 : len(quoted)-1])
	inShell := "'" + strings.ReplaceAll(publicURL, "'", `'\''`) + "'"
	out := map[string][]byte{}
	err = fs.WalkDir(files, root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		content, err := files.ReadFile(path)
		if err != nil {
			return err
		}
		address := inJSON
		if strings.HasSuffix(path, ".sh") {
			address = inShell
		}
		out[strings.TrimPrefix(path, root+"/")] = []byte(strings.ReplaceAll(string(content), placeholder, address))
		return nil
	})
	if err != nil {
		return nil, err
	}
	h := sha256.New()
	for _, path := range slices.Sorted(maps.Keys(out)) {
		_, _ = fmt.Fprintf(h, "%s %d\n%s", path, len(out[path]), out[path])
	}
	name := []byte("1.0.0+" + hex.EncodeToString(h.Sum(nil))[:12])
	for path, content := range out {
		out[path] = bytes.ReplaceAll(content, []byte(version), name)
	}
	return out, nil
}

// Repo returns the repository people install the plugins from.
func Repo(publicURL string) (*gitrepo.Repo, error) {
	f, err := Files(publicURL)
	if err != nil {
		return nil, err
	}
	return gitrepo.New(f)
}
