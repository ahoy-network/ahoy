package filemem_test

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/file/adapters/filemem"
	"github.com/ahoy-network/ahoy/server/internal/file/filetest"
)

func TestContracts(t *testing.T) {
	filetest.RunRepositoryContract(t, func(*testing.T) file.Repository { return filemem.New() })
	filetest.RunStorageContract(t, filemem.NewStorage())
}
