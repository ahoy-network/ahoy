package cli

import (
	"path/filepath"
	"regexp"
)

// brewed is where Homebrew keeps one version of this program. It deletes that
// folder when it installs the next one.
var brewed = regexp.MustCompile(`^(.*)/Cellar/([^/]+)/[^/]+/bin/([^/]+)$`)

// self returns where this program is, for the agents to start it from now on,
// and whether Homebrew installed it. Then it is the link that Homebrew moves to
// each new version.
func (c *CLI) self() (exe string, homebrew bool, err error) {
	if exe, err = c.Exe(); err != nil {
		return "", false, err
	}
	file := exe
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		file = real
	}
	if at := brewed.FindStringSubmatch(file); at != nil {
		return filepath.Join(at[1], "opt", at[2], "bin", at[3]), true, nil
	}
	return exe, false, nil
}
