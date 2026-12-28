package filedisk_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/file/adapters/filedisk"
	"github.com/ahoy-network/ahoy/server/internal/file/filetest"
)

func TestStorageContract(t *testing.T) {
	s, err := filedisk.New(filepath.Join(t.TempDir(), "a", "files"))
	if err != nil {
		t.Fatal(err)
	}
	filetest.RunStorageContract(t, s)
}

func TestADirectoryThatCannotBeWrittenIsRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "taken")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := filedisk.New(path); err == nil {
		t.Fatal("want an error")
	}
}
