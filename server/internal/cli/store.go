package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// credential is how this machine is signed in, and where.
type credential struct {
	Server string `json:"server"`
	Secret string `json:"secret"`
}

func (c *CLI) path() (string, error) {
	if c.Dir == "" {
		return "", errors.New("this user has no configuration directory to keep the sign-in in")
	}
	return filepath.Join(c.Dir, "credentials.json"), nil
}

// load returns errSignedOut when there is no credential.
func (c *CLI) load() (credential, error) {
	path, err := c.path()
	if err != nil {
		return credential{}, err
	}
	raw, err := read(path)
	if errors.Is(err, fs.ErrNotExist) {
		return credential{}, errSignedOut
	}
	if err != nil {
		return credential{}, err
	}
	var have credential
	if err := json.Unmarshal(raw, &have); err != nil || have.Server == "" || have.Secret == "" {
		return credential{}, fmt.Errorf("%s is damaged; delete it and run `ahoy login`", path)
	}
	return have, nil
}

// save replaces the credential in one step, readable only by this user.
func (c *CLI) save(have credential) error {
	path, err := c.path()
	if err != nil {
		return err
	}
	raw, err := json.MarshalIndent(have, "", "  ")
	if err != nil {
		return err
	}
	return replace(path, append(raw, '\n'), 0o600)
}

// replace writes a whole file in one step: nobody reads half of it.
func replace(path string, raw []byte, mode fs.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".ahoy-*") // created with mode 0600
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, err = tmp.Write(raw)
	if err = errors.Join(err, tmp.Chmod(mode), tmp.Close()); err != nil {
		return err
	}
	return patiently(func() error { return os.Rename(tmp.Name(), path) })
}

// drop deletes a file that another process may be reading.
func drop(path string) { _ = patiently(func() error { return os.Remove(path) }) }

// read reads a file that another process may be replacing.
func read(path string) (raw []byte, err error) {
	err = patiently(func() error { raw, err = os.ReadFile(path); return err })
	return raw, err
}

func (c *CLI) forget() error {
	path, err := c.path()
	if err != nil {
		return err
	}
	return os.Remove(path)
}
