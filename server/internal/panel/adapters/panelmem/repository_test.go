package panelmem_test

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/panel"
	"github.com/ahoy-network/ahoy/server/internal/panel/adapters/panelmem"
	"github.com/ahoy-network/ahoy/server/internal/panel/paneltest"
)

func TestMemoryRepositoryContract(t *testing.T) {
	paneltest.RunRepositoryContract(t, func(*testing.T, ...paneltest.Place) panel.Repository { return panelmem.New() })
}
