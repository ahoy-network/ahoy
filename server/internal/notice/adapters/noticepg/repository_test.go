package noticepg_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/database/dbtest"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/message/adapters/messagepg"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/notice/adapters/noticepg"
	"github.com/ahoy-network/ahoy/server/internal/notice/noticesvc"
	"github.com/ahoy-network/ahoy/server/internal/notice/noticetest"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/room/adapters/roompg"
	"github.com/ahoy-network/ahoy/server/internal/secretbox"
	"github.com/ahoy-network/ahoy/server/internal/setting"
	"github.com/ahoy-network/ahoy/server/internal/team"
)

func TestPostgresRepositoryContract(t *testing.T) {
	dbtest.URL(t) // skip cleanly when AHOY_TEST_DATABASE_URL is unset
	noticetest.RunRepositoryContract(t, func(t *testing.T, rooms noticetest.Rooms) notice.Repository {
		pool := dbtest.Pool(t)
		for id, tenant := range rooms {
			r := room.New(tenant, room.Settings{Slug: "r-" + id.String()[:8], Name: "Room"}, time.Now())
			r.ID = id
			if err := roompg.New(pool).Create(t.Context(), r); err != nil {
				t.Fatal(err)
			}
		}
		return noticepg.New(pool, box(t))
	})
}

func box(t *testing.T) *secretbox.Box {
	b, err := secretbox.New(strings.Repeat("k", secretbox.MinSecretLen))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestTheSigningKeyIsSealed(t *testing.T) {
	dbtest.URL(t) // skip cleanly when AHOY_TEST_DATABASE_URL is unset
	pool, ctx := dbtest.Pool(t), t.Context()
	r := room.New(identity.NewTenantID(), room.Settings{Slug: "dev", Name: "Dev"}, time.Now())
	if err := roompg.New(pool).Create(ctx, r); err != nil {
		t.Fatal(err)
	}
	s := notice.Source{ID: identity.NewNoticeSourceID(), Tenant: r.Tenant, Room: r.ID, Kind: notice.KindHook, Name: "GitHub", Hash: []byte("x"),
		CreatedBy: identity.NewUserID(), CreatedAt: time.Now(), Recipe: notice.Written{Known: "github"}, SignKey: "a very secret key"}
	if err := noticepg.New(pool, box(t)).Create(ctx, s); err != nil {
		t.Fatal(err)
	}
	var kept string
	if err := pool.QueryRow(ctx, `SELECT s::text || encode(sign_key, 'escape') FROM notice_sources s`).Scan(&kept); err != nil || strings.Contains(kept, "secret key") {
		t.Errorf("it is there to read: %s %v", kept, err)
	}
	other, err := secretbox.New(strings.Repeat("z", secretbox.MinSecretLen))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := noticepg.New(pool, other).Find(ctx, r.Tenant, s.ID); err != nil || got.SignKey != "" || got.Recipe.Known != "github" {
		t.Errorf("with another secret: %+v %v", got, err)
	}
}

func TestTheSecretsOfAConnectorAreSealed(t *testing.T) {
	dbtest.URL(t) // skip cleanly when AHOY_TEST_DATABASE_URL is unset
	pool, ctx := dbtest.Pool(t), t.Context()
	r := room.New(identity.NewTenantID(), room.Settings{Slug: "dev", Name: "Dev"}, time.Now())
	if err := roompg.New(pool).Create(ctx, r); err != nil {
		t.Fatal(err)
	}
	id := identity.NewNoticeSourceID()
	repo := noticepg.New(pool, box(t))
	if err := repo.Create(ctx, notice.Source{ID: id, Tenant: r.Tenant, Room: r.ID, Kind: notice.KindApp, Name: "Mail", Hash: []byte("x"), CreatedBy: identity.NewUserID(), CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveConfiguration(ctx, r.Tenant, id, notice.Configuration{
		Specs:  []setting.Spec{{ID: "from", Name: "From", Type: setting.Text}, {ID: "token", Name: "Token", Type: setting.Secret}},
		Chosen: map[string]string{"from": "shop", "token": "a very secret token"}, Revision: 1, At: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	var kept string
	if err := pool.QueryRow(ctx, `SELECT s::text || encode(secrets, 'escape') FROM notice_settings s`).Scan(&kept); err != nil || strings.Contains(kept, "secret token") {
		t.Errorf("it is there to read: %s %v", kept, err)
	}
	other, err := secretbox.New(strings.Repeat("z", secretbox.MinSecretLen))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := noticepg.New(pool, other).Configuration(ctx, r.Tenant, id); err != nil || got.Chosen["token"] != "" || got.Chosen["from"] != "shop" {
		t.Errorf("with another secret: %+v %v", got, err)
	}
}

func TestPostgresOutboxContract(t *testing.T) {
	dbtest.URL(t) // skip cleanly when AHOY_TEST_DATABASE_URL is unset
	noticetest.RunOutboxContract(t, conversation)
}

func TestPostgresToolsContract(t *testing.T) {
	dbtest.URL(t) // skip cleanly when AHOY_TEST_DATABASE_URL is unset
	noticetest.RunToolsContract(t, conversation)
}

func conversation(t *testing.T, messages int) (notice.Repository, noticetest.Conversation) {
	pool, ctx, now := dbtest.Pool(t), t.Context(), time.Now().UTC()
	r := room.New(identity.NewTenantID(), room.Settings{Slug: "sales", Name: "Sales"}, now)
	if err := roompg.New(pool).Create(ctx, r); err != nil {
		t.Fatal(err)
	}
	c := noticetest.Conversation{Tenant: r.Tenant, Source: identity.NewNoticeSourceID()}
	repo, said := noticepg.New(pool, box(t)), messagepg.New(pool)
	if err := repo.Create(ctx, notice.Source{ID: c.Source, Tenant: r.Tenant, Room: r.ID, Kind: notice.KindApp, Name: "WhatsApp", Hash: []byte("x"), CreatedBy: identity.NewUserID(), CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if _, err := said.Lock(ctx, r.Tenant, r.ID); err != nil { // begins the conversation
		t.Fatal(err)
	}
	for i := range messages {
		m := message.Message{ID: identity.NewMessageID(), Tenant: r.Tenant, Room: r.ID, Seq: int64(i + 1), Rev: int64(i + 1), Body: "hi", CreatedAt: now,
			Author: message.Author{Tenant: r.Tenant, Participant: room.Participant{User: identity.NewUserID()}}}
		if err := said.Add(ctx, m); err != nil {
			t.Fatal(err)
		}
		c.Messages = append(c.Messages, m.ID)
	}
	return repo, c
}

type everyone struct{ team.Places }

func (everyone) Recent(context.Context, identity.TenantID, identity.UserID) (team.Standing, error) {
	return team.Standing{Active: true, Permissions: []permission.Permission{permission.MessageSend}}, nil
}

// posts keeps what is posted, and takes its time.
type posts struct {
	message.Commands
	mu     sync.Mutex
	roots  []identity.MessageID
	inside []identity.MessageID
}

func (p *posts) Post(_ context.Context, _ identity.TenantID, _ room.Participant, _ identity.RoomID, input message.Post) (message.View, error) {
	time.Sleep(10 * time.Millisecond)
	p.mu.Lock()
	defer p.mu.Unlock()
	m := message.Message{ID: identity.NewMessageID(), Thread: input.Thread}
	if m.Thread.IsZero() {
		p.roots = append(p.roots, m.ID)
	} else {
		p.inside = append(p.inside, m.Thread)
	}
	return message.View{Message: m}, nil
}

func TestManyAtOnceBeginOneThread(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx, now := t.Context(), time.Now().UTC()
	r := room.New(identity.NewTenantID(), room.Settings{Slug: "launch", Name: "Launch"}, now)
	if err := roompg.New(pool).Create(ctx, r); err != nil {
		t.Fatal(err)
	}
	secret, err := notice.NewSecret(notice.KindHook, r.Tenant)
	if err != nil {
		t.Fatal(err)
	}
	repo, said := noticepg.New(pool, box(t)), &posts{}
	if err := repo.Create(ctx, notice.Source{
		ID: identity.NewNoticeSourceID(), Tenant: r.Tenant, Room: r.ID, Kind: notice.KindHook, Name: "GitHub", Hash: notice.HashOf(secret), CreatedBy: identity.NewUserID(), CreatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	const senders = 12
	var all sync.WaitGroup
	for i := range senders {
		all.Go(func() {
			svc := noticesvc.New(noticesvc.Deps{Repository: repo, Messages: said, Places: everyone{}, Tx: database.NewRunner(pool), Events: &eventtest.Recorder{}})
			if err := svc.Receive(ctx, secret, notice.Send{Body: fmt.Appendf(nil, `{"text":"%d","thread":"pr-1"}`, i)}); err != nil {
				t.Error(err)
			}
		})
	}
	all.Wait()
	if len(said.roots) != 1 || len(said.inside) != senders-1 {
		t.Fatalf("%d threads and %d replies", len(said.roots), len(said.inside))
	}
	for _, root := range said.inside {
		if root != said.roots[0] {
			t.Fatalf("a reply went to %v", root)
		}
	}
}
