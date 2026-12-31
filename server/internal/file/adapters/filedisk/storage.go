// Package filedisk is the file.Storage of a server that keeps files on its own
// disk, one per file under the directory of its tenant.
package filedisk

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Storage keeps files under a directory.
type Storage struct{ root string }

var _ file.Storage = (*Storage)(nil)

// New returns a Storage under root, which it creates. It fails when it cannot
// write there, so a server without its disk does not start.
func New(root string) (*Storage, error) {
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, errx.Wrap(err, "create the directory for files", errx.TypeInternal)
	}
	probe, err := os.CreateTemp(root, ".probe-*")
	if err != nil {
		return nil, errx.Wrap(err, "write in the directory for files", errx.TypeInternal)
	}
	_ = probe.Close()
	return &Storage{root: root}, errx.Wrap(os.Remove(probe.Name()), "write in the directory for files", errx.TypeInternal)
}

// path has only ids, so nothing of what a person writes reaches it.
func (s *Storage) path(tenant identity.TenantID, id identity.FileID) string {
	return filepath.Join(s.root, tenant.String(), id.String())
}

// Write implements file.Storage.
func (s *Storage) Write(_ context.Context, tenant identity.TenantID, id identity.FileID, offset int64, data []byte) error {
	path := s.path(tenant, id)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return failed(err)
	}
	out, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return failed(err)
	}
	_, err = out.WriteAt(data, offset)
	if err == nil {
		err = out.Sync()
	}
	return failed(errors.Join(err, out.Close()))
}

func failed(err error) error {
	if errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT) {
		return file.Full()
	}
	return errx.Wrap(err, "store file", errx.TypeInternal)
}

// Open implements file.Storage.
func (s *Storage) Open(_ context.Context, tenant identity.TenantID, id identity.FileID) (io.ReadSeekCloser, error) {
	return open(s.path(tenant, id))
}

func open(path string) (io.ReadSeekCloser, error) {
	in, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, file.NotFound()
	}
	if err != nil {
		return nil, errx.Wrap(err, "open file", errx.TypeInternal)
	}
	return in, nil
}

func (s *Storage) thumbnail(tenant identity.TenantID, id identity.FileID) string {
	return s.path(tenant, id) + ".small"
}

// WriteThumbnail implements file.Storage.
func (s *Storage) WriteThumbnail(_ context.Context, tenant identity.TenantID, id identity.FileID, data []byte) error {
	path := s.thumbnail(tenant, id)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return failed(err)
	}
	part, err := os.CreateTemp(filepath.Dir(path), ".small-*")
	if err != nil {
		return failed(err)
	}
	_, err = part.Write(data)
	if err = errors.Join(err, part.Close()); err == nil {
		err = os.Rename(part.Name(), path)
	}
	if err != nil {
		err = errors.Join(err, os.Remove(part.Name()))
	}
	return failed(err)
}

// OpenThumbnail implements file.Storage.
func (s *Storage) OpenThumbnail(_ context.Context, tenant identity.TenantID, id identity.FileID) (io.ReadSeekCloser, error) {
	return open(s.thumbnail(tenant, id))
}

// Delete implements file.Storage.
func (s *Storage) Delete(_ context.Context, tenant identity.TenantID, id identity.FileID) error {
	for _, path := range []string{s.thumbnail(tenant, id), s.path(tenant, id)} {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return errx.Wrap(err, "delete file", errx.TypeInternal)
		}
	}
	return nil
}

// DeleteAll implements file.Storage.
func (s *Storage) DeleteAll(_ context.Context, tenant identity.TenantID) error {
	if tenant.IsZero() {
		return errx.Internal("delete the files of no tenant")
	}
	return errx.Wrap(os.RemoveAll(filepath.Join(s.root, tenant.String())), "delete files", errx.TypeInternal)
}
