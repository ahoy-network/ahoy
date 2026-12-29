package connectedappmem_test

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/connectedapp"
	"github.com/ahoy-network/ahoy/server/internal/connectedapp/adapters/connectedappmem"
	"github.com/ahoy-network/ahoy/server/internal/connectedapp/connectedapptest"
)

func TestRepositoryContract(t *testing.T) {
	connectedapptest.RunRepositoryContract(t, func(*testing.T) connectedapp.Repository { return connectedappmem.New() })
}
