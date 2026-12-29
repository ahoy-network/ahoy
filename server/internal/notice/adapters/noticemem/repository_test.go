package noticemem_test

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/notice/adapters/noticemem"
	"github.com/ahoy-network/ahoy/server/internal/notice/noticetest"
)

func TestMemoryRepositoryContract(t *testing.T) {
	noticetest.RunRepositoryContract(t, func(*testing.T, noticetest.Rooms) notice.Repository { return noticemem.New() })
}
