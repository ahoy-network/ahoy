package picturemem_test

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/picture"
	"github.com/ahoy-network/ahoy/server/internal/picture/adapters/picturemem"
	"github.com/ahoy-network/ahoy/server/internal/picture/picturetest"
)

func TestMemoryRepositoryContract(t *testing.T) {
	picturetest.RunRepositoryContract(t, func(*testing.T) picture.Repository { return picturemem.New() })
}
