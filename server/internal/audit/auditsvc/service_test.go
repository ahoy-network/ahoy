package auditsvc_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/audit"
	"github.com/ahoy-network/ahoy/server/internal/audit/adapters/auditmem"
	"github.com/ahoy-network/ahoy/server/internal/audit/auditsvc"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
)

func TestRecordValidatesThenAppends(t *testing.T) {
	ctx, svc, tenant := context.Background(), auditsvc.New(auditmem.New()), identity.NewTenantID()
	var ex *errx.Error
	if err := svc.Record(ctx, audit.Entry{Tenant: tenant}); !errors.As(err, &ex) || ex.Type != errx.TypeValidation {
		t.Fatalf("want validation, got %v", err)
	}
	if err := svc.Record(ctx, audit.Entry{ID: identity.NewEventID(), Tenant: tenant, Action: "room.created", SubjectKind: "room", SubjectID: "1", OccurredAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if page, err := svc.List(ctx, tenant, audit.Filter{}, query.Pagination{}); err != nil || page.Page.Total != 1 {
		t.Fatalf("list: %+v %v", page, err)
	}
}
