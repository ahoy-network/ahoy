// Package filemem is an in-memory file.Repository and file.Storage for unit
// tests. The shared contract suites keep them aligned with the real ones.
package filemem

import (
	"bytes"
	"context"
	"io"
	"maps"
	"sync"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Repository is an in-memory file.Repository.
type Repository struct {
	mu       sync.Mutex
	policies map[identity.TenantID]file.Policy
	files    []file.File
}

var _ file.Repository = (*Repository)(nil)

// New returns an empty repository.
func New() *Repository { return &Repository{policies: map[identity.TenantID]file.Policy{}} }

// Policy implements file.Repository.
func (r *Repository) Policy(_ context.Context, tenant identity.TenantID) (file.Policy, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if p, ok := r.policies[tenant]; ok {
		return p, nil
	}
	return file.DefaultPolicy(), nil
}

// LockPolicy implements file.Repository, without holding anything.
func (r *Repository) LockPolicy(ctx context.Context, tenant identity.TenantID) (file.Policy, error) {
	return r.Policy(ctx, tenant)
}

// SavePolicy implements file.Repository.
func (r *Repository) SavePolicy(_ context.Context, tenant identity.TenantID, p file.Policy, _ identity.UserID, _ time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.policies[tenant] = p
	return nil
}

// Used implements file.Repository.
func (r *Repository) Used(_ context.Context, tenant identity.TenantID) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var used int64
	for _, f := range r.files {
		if f.Tenant == tenant {
			used += f.Size
		}
	}
	return used, nil
}

// Create implements file.Repository.
func (r *Repository) Create(_ context.Context, f file.File) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.files = append(r.files, f)
	return nil
}

// at expects the caller to hold the lock.
func (r *Repository) at(tenant identity.TenantID, id identity.FileID) (int, error) {
	for i, f := range r.files {
		if f.Tenant == tenant && f.ID == id {
			return i, nil
		}
	}
	return 0, file.NotFound()
}

// Find implements file.Repository.
func (r *Repository) Find(_ context.Context, tenant identity.TenantID, id identity.FileID) (file.File, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	i, err := r.at(tenant, id)
	if err != nil {
		return file.File{}, err
	}
	return r.files[i], nil
}

// Lock implements file.Repository, without holding anything.
func (r *Repository) Lock(ctx context.Context, tenant identity.TenantID, id identity.FileID) (file.File, error) {
	return r.Find(ctx, tenant, id)
}

// Update implements file.Repository.
func (r *Repository) Update(_ context.Context, f file.File) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	i, err := r.at(f.Tenant, f.ID)
	if err != nil {
		return err
	}
	r.files[i] = f
	return nil
}

// Delete implements file.Repository.
func (r *Repository) Delete(_ context.Context, tenant identity.TenantID, id identity.FileID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	i, err := r.at(tenant, id)
	if err != nil {
		return err
	}
	r.files = append(r.files[:i], r.files[i+1:]...)
	return nil
}

func (r *Repository) ids(tenant identity.TenantID, limit int, match func(file.File) bool) []identity.FileID {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []identity.FileID{}
	for _, f := range r.files {
		if f.Tenant == tenant && match(f) && len(out) < limit {
			out = append(out, f.ID)
		}
	}
	return out
}

// Expired implements file.Repository.
func (r *Repository) Expired(_ context.Context, tenant identity.TenantID, now time.Time, limit int) ([]identity.FileID, error) {
	return r.ids(tenant, limit, func(f file.File) bool { return f.ExpiresAt != nil && !f.ExpiresAt.After(now) }), nil
}

// InRoom implements file.Repository.
func (r *Repository) InRoom(_ context.Context, tenant identity.TenantID, room identity.RoomID, limit int) ([]identity.FileID, error) {
	return r.ids(tenant, limit, func(f file.File) bool { return f.Room == room }), nil
}

type key struct {
	tenant identity.TenantID
	id     identity.FileID
}

// Storage is an in-memory file.Storage.
type Storage struct {
	mu      sync.Mutex
	content map[key][]byte
	small   map[key][]byte
}

var _ file.Storage = (*Storage)(nil)

// NewStorage returns an empty storage.
func NewStorage() *Storage { return &Storage{content: map[key][]byte{}, small: map[key][]byte{}} }

// Write implements file.Storage.
func (s *Storage) Write(_ context.Context, tenant identity.TenantID, id identity.FileID, offset int64, data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k, end := key{tenant, id}, int(offset)+len(data)
	next := make([]byte, max(end, len(s.content[k])))
	copy(next, s.content[k])
	copy(next[offset:], data)
	s.content[k] = next
	return nil
}

type reader struct{ *bytes.Reader }

func (reader) Close() error { return nil }

// Open implements file.Storage.
func (s *Storage) Open(_ context.Context, tenant identity.TenantID, id identity.FileID) (io.ReadSeekCloser, error) {
	return s.open(s.content, key{tenant, id})
}

func (s *Storage) open(in map[key][]byte, k key) (io.ReadSeekCloser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, ok := in[k]
	if !ok {
		return nil, file.NotFound()
	}
	return reader{bytes.NewReader(data)}, nil
}

// WriteThumbnail implements file.Storage.
func (s *Storage) WriteThumbnail(_ context.Context, tenant identity.TenantID, id identity.FileID, data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.small[key{tenant, id}] = bytes.Clone(data)
	return nil
}

// OpenThumbnail implements file.Storage.
func (s *Storage) OpenThumbnail(_ context.Context, tenant identity.TenantID, id identity.FileID) (io.ReadSeekCloser, error) {
	return s.open(s.small, key{tenant, id})
}

// Delete implements file.Storage.
func (s *Storage) Delete(_ context.Context, tenant identity.TenantID, id identity.FileID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.content, key{tenant, id})
	delete(s.small, key{tenant, id})
	return nil
}

// DeleteAll implements file.Storage.
func (s *Storage) DeleteAll(_ context.Context, tenant identity.TenantID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, of := range []map[key][]byte{s.content, s.small} {
		maps.DeleteFunc(of, func(k key, _ []byte) bool { return k.tenant == tenant })
	}
	return nil
}
