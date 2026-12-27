package contextdocmem_test

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/contextdoc"
	"github.com/ahoy-network/ahoy/server/internal/contextdoc/adapters/contextdocmem"
	"github.com/ahoy-network/ahoy/server/internal/contextdoc/contextdoctest"
)

func TestMemoryRepositoryContract(t *testing.T) {
	contextdoctest.RunRepositoryContract(t, func(*testing.T) (contextdoc.Repository, func(contextdoc.Doc)) {
		return contextdocmem.New(), func(contextdoc.Doc) {}
	})
}
