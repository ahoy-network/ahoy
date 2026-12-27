package auditmem_test

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/audit"
	"github.com/ahoy-network/ahoy/server/internal/audit/adapters/auditmem"
	"github.com/ahoy-network/ahoy/server/internal/audit/audittest"
)

func TestMemoryRepositoryContract(t *testing.T) {
	audittest.RunRepositoryContract(t, func(*testing.T) audit.Repository { return auditmem.New() })
}
