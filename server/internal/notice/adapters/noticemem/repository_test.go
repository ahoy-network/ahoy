package noticemem_test

import (
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/notice/adapters/noticemem"
	"github.com/ahoy-network/ahoy/server/internal/notice/noticetest"
)

func TestMemoryRepositoryContract(t *testing.T) {
	noticetest.RunRepositoryContract(t, func(*testing.T, noticetest.Rooms) notice.Repository { return noticemem.New() })
}

func TestMemoryOutboxContract(t *testing.T) {
	noticetest.RunOutboxContract(t, conversation)
}

func TestMemoryToolsContract(t *testing.T) {
	noticetest.RunToolsContract(t, conversation)
}

func conversation(t *testing.T, messages int) (notice.Repository, noticetest.Conversation) {
	c := noticetest.Conversation{Tenant: identity.NewTenantID(), Source: identity.NewNoticeSourceID()}
	for range messages {
		c.Messages = append(c.Messages, identity.NewMessageID())
	}
	repo := noticemem.New()
	if err := repo.Create(t.Context(), notice.Source{ID: c.Source, Tenant: c.Tenant, Room: identity.NewRoomID(), Kind: notice.KindApp, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	return repo, c
}
