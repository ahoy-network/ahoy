package contextdochttp_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/contextdoc"
	"github.com/ahoy-network/ahoy/server/internal/contextdoc/adapters/contextdochttp"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/gofiber/fiber/v3"
)

const at = "2026-01-02T03:04:05Z"

// stub answers with one version and remembers what it was asked.
type stub struct {
	tenant  identity.TenantID
	user    identity.UserID
	view    contextdoc.View
	doc     contextdoc.Doc
	who     room.Participant
	section contextdoc.Section
	asked   any
	room    identity.RoomID // of what waits
}

func (s *stub) note(doc contextdoc.Doc, who room.Participant, section contextdoc.Section, asked any) {
	s.doc, s.who, s.section, s.asked = doc, who, section, asked
}

func (s *stub) Save(_ context.Context, doc contextdoc.Doc, who room.Participant, section contextdoc.Section, in contextdoc.Save) (contextdoc.Saved, error) {
	s.note(doc, who, section, in)
	if in.Base == 1 {
		return contextdoc.Saved{}, errx.Conflict("this section has changed").WithDetail("version", int64(2))
	}
	return contextdoc.Saved{View: s.view}, nil
}

func (s *stub) Approve(_ context.Context, doc contextdoc.Doc, who room.Participant, id identity.ContextProposalID, in contextdoc.Approve) (contextdoc.View, error) {
	s.note(doc, who, "", []any{id, in})
	return s.view, nil
}

func (s *stub) Reject(_ context.Context, doc contextdoc.Doc, who room.Participant, id identity.ContextProposalID) error {
	s.note(doc, who, "", id)
	return nil
}

func (s *stub) ForgetWorkspace(context.Context, identity.TenantID, identity.WorkspaceID) error {
	return nil
}

func (s *stub) Proposals(_ context.Context, doc contextdoc.Doc, who room.Participant, _ contextdoc.ProposalFilter, page query.Pagination) (query.Paginated[contextdoc.ProposalView], error) {
	s.note(doc, who, "", page)
	p := contextdoc.ProposalView{By: s.view.By, Proposal: contextdoc.Proposal{
		Section: contextdoc.SectionGoal, Base: 3, Body: "text", Author: s.view.Author, CreatedAt: s.view.CreatedAt,
	}}
	return query.Paginated[contextdoc.ProposalView]{Items: []contextdoc.ProposalView{p}, Page: query.Page{Total: 1}}, nil
}

func (s *stub) Waiting(_ context.Context, tenant identity.TenantID, user identity.UserID, page query.Pagination) (query.Paginated[contextdoc.Waiting], error) {
	found, _ := s.Proposals(context.Background(), contextdoc.Doc{Tenant: tenant}, room.Participant{User: user}, contextdoc.ProposalFilter{}, page)
	r := room.Room{ID: s.room, Settings: room.Settings{Slug: "launch", Name: "Launch"}}
	return query.Paginated[contextdoc.Waiting]{Items: []contextdoc.Waiting{{ProposalView: found.Items[0], Room: r}}, Page: found.Page}, nil
}

func (s *stub) Revert(_ context.Context, doc contextdoc.Doc, who room.Participant, section contextdoc.Section, in contextdoc.Revert) (contextdoc.View, error) {
	s.note(doc, who, section, in)
	return s.view, nil
}

func (s *stub) Get(_ context.Context, doc contextdoc.Doc, who room.Participant) (contextdoc.Document, error) {
	s.note(doc, who, "", nil)
	return contextdoc.Document{
		Agent:    room.Named{Handle: "ann/laptop", Name: "Laptop"},
		Sections: []contextdoc.View{s.view, {Version: contextdoc.Version{Section: contextdoc.SectionStatus}}},
		Actions:  []contextdoc.Action{contextdoc.ActionEdit},
	}, nil
}

func (s *stub) Versions(_ context.Context, doc contextdoc.Doc, who room.Participant, section contextdoc.Section, page query.Pagination) (query.Paginated[contextdoc.View], error) {
	s.note(doc, who, section, page)
	return query.Paginated[contextdoc.View]{Items: []contextdoc.View{s.view}, Page: query.Page{Limit: page.Limit, Total: 1}}, nil
}

func (s *stub) Version(_ context.Context, doc contextdoc.Doc, who room.Participant, section contextdoc.Section, number int64) (contextdoc.View, error) {
	s.note(doc, who, section, number)
	return s.view, nil
}

func newStub() *stub {
	agent := room.Participant{User: identity.NewUserID(), Workspace: identity.NewWorkspaceID()}
	return &stub{tenant: identity.NewTenantID(), user: identity.NewUserID(), room: identity.NewRoomID(), view: contextdoc.View{
		Version: contextdoc.Version{
			Section: contextdoc.SectionGoal, Number: 3, Body: "", RevertedFrom: 1,
			Author:    contextdoc.Author{Participant: agent, Tool: "claude"},
			CreatedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
		},
		By: room.Named{Handle: "bob/server", Name: "Server"},
	}}
}

// wire is how the stub's version reads, without its text.
func (s *stub) wire() map[string]any {
	return map[string]any{
		"section": "goal", "version": 3.0, "reverted_from": 1.0, "created_at": at,
		"author": map[string]any{
			"kind": "agent", "user_id": s.view.Author.User.String(), "workspace_id": s.view.Author.Workspace.String(),
			"handle": "bob/server", "name": "Server", "tool": "claude",
		},
	}
}

func call(t *testing.T, s *stub, held permission.Permission, method, path, send string) (int, map[string]any) {
	t.Helper()
	app := fiber.New(fiber.Config{Immutable: true, ErrorHandler: httpx.ErrorHandler(slog.New(slog.NewTextHandler(io.Discard, nil)))})
	r := app.Group("/api/v1", func(c fiber.Ctx) error {
		httpx.SetPrincipal(c, identity.Principal{User: s.user, Tenant: s.tenant})
		return c.Next()
	})
	contextdochttp.New(s, s).Register(r, func(p permission.Permission) fiber.Handler {
		return func(c fiber.Ctx) error {
			if p != held {
				return errx.Forbidden("missing permission")
			}
			return c.Next()
		}
	})
	res, err := app.Test(httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(send)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	out := map[string]any{}
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func TestRoutes(t *testing.T) {
	in, agent := identity.NewRoomID(), identity.NewWorkspaceID()
	for _, base := range []struct {
		path string
		read permission.Permission
		doc  func(identity.TenantID) contextdoc.Doc
	}{
		{"/rooms/" + in.String() + "/context", permission.RoomRead, func(t identity.TenantID) contextdoc.Doc { return contextdoc.OfRoom(t, in) }},
		{"/workspaces/" + agent.String() + "/context", permission.WorkspaceRead, func(t identity.TenantID) contextdoc.Doc { return contextdoc.OfWorkspace(t, agent) }},
	} {
		for _, tc := range []struct {
			method, path, send string
			needs              permission.Permission
			section            contextdoc.Section
			asked              any
		}{
			{"GET", "", "", base.read, "", nil},
			{"PUT", "/goal", `{"base_version":2,"body":"x","tool":"fake","author":"eve"}`, permission.ContextWrite, "goal", contextdoc.Save{Base: 2, Body: "x"}},
			{"POST", "/goal/revert", `{"base_version":2,"version":1}`, permission.ContextWrite, "goal", contextdoc.Revert{Base: 2, Version: 1}},
			{"GET", "/goal/versions?limit=5", "", base.read, "goal", query.Pagination{Limit: 5}},
			{"GET", "/goal/versions/3", "", base.read, "goal", int64(3)},
		} {
			name, s := tc.method+" "+base.path+tc.path, newStub()
			status, body := call(t, s, tc.needs, tc.method, base.path+tc.path, tc.send)
			if status != 200 {
				t.Errorf("%s: %d %v", name, status, body)
			}
			if s.doc != base.doc(s.tenant) || s.who != (room.Participant{User: s.user}) || s.section != tc.section || !reflect.DeepEqual(s.asked, tc.asked) {
				t.Errorf("%s: asked %+v", name, s)
			}
			if status, _ := call(t, newStub(), permission.MessageSend, tc.method, base.path+tc.path, tc.send); status != 403 {
				t.Errorf("%s without permission: %d", name, status)
			}
			bad := strings.Replace(base.path, in.String(), "nope", 1)
			bad = strings.Replace(bad, agent.String(), "nope", 1)
			if status, _ := call(t, newStub(), tc.needs, tc.method, bad+tc.path, tc.send); status != 404 {
				t.Errorf("%s with a malformed id: %d", name, status)
			}
		}
	}
}

func TestWireFormat(t *testing.T) {
	s := newStub()
	bare, full := s.wire(), s.wire()
	full["body"] = "" // an emptied section still says so
	path := "/rooms/" + identity.NewRoomID().String() + "/context"

	_, body := call(t, s, permission.RoomRead, "GET", path, "")
	want := map[string]any{"sections": []any{full, map[string]any{"section": "status", "version": 0.0, "body": ""}}, "actions": []any{"edit"}}
	if !reflect.DeepEqual(body, want) {
		t.Errorf("document:\n got %v\nwant %v", body, want)
	}
	_, body = call(t, s, permission.WorkspaceRead, "GET", "/workspaces/"+identity.NewWorkspaceID().String()+"/context", "")
	if !reflect.DeepEqual(body["agent"], map[string]any{"handle": "ann/laptop", "name": "Laptop"}) {
		t.Errorf("agent: %v", body["agent"])
	}
	_, body = call(t, s, permission.RoomRead, "GET", path+"/goal/versions", "")
	if got := body["items"].([]any)[0]; !reflect.DeepEqual(got, bare) {
		t.Errorf("history:\n got %v\nwant %v", got, bare)
	}
	if _, body = call(t, s, permission.RoomRead, "GET", path+"/goal/versions/3", ""); !reflect.DeepEqual(body, full) {
		t.Errorf("version:\n got %v\nwant %v", body, full)
	}
}

func TestProposals(t *testing.T) {
	in, id := identity.NewRoomID(), identity.NewContextProposalID()
	path := "/rooms/" + in.String() + "/context/proposals"
	for _, tc := range []struct {
		method, path, send string
		needs              permission.Permission
		asked              any
		want               int
	}{
		{"GET", "?limit=5", "", permission.RoomRead, query.Pagination{Limit: 5}, 200},
		{"POST", "/" + id.String() + "/approve", `{"base_version":3}`, permission.ContextWrite, []any{id, contextdoc.Approve{Base: 3}}, 200},
		{"POST", "/" + id.String() + "/reject", "", permission.ContextWrite, id, 204},
	} {
		s := newStub()
		status, body := call(t, s, tc.needs, tc.method, path+tc.path, tc.send)
		if status != tc.want || s.doc != contextdoc.OfRoom(s.tenant, in) || s.who != (room.Participant{User: s.user}) || !reflect.DeepEqual(s.asked, tc.asked) {
			t.Errorf("%s %s: %d %v, asked %+v", tc.method, tc.path, status, body, s)
		}
		if status, _ := call(t, newStub(), permission.MessageSend, tc.method, path+tc.path, tc.send); status != 403 {
			t.Errorf("%s %s without permission: %d", tc.method, tc.path, status)
		}
		if tc.method == "POST" {
			bad := strings.Replace(tc.path, id.String(), "nope", 1)
			if status, _ := call(t, newStub(), tc.needs, tc.method, path+bad, tc.send); status != 404 {
				t.Errorf("%s with a malformed id: %d", bad, status)
			}
		}
	}

	s := newStub()
	_, body := call(t, s, permission.RoomRead, "GET", path, "")
	want := map[string]any{
		"id": identity.ContextProposalID{}.String(), "section": "goal", "base_version": 3.0, "body": "text", "created_at": at,
		"author": s.wire()["author"],
	}
	if got := body["items"].([]any)[0]; !reflect.DeepEqual(got, want) {
		t.Errorf("proposal:\n got %v\nwant %v", got, want)
	}

	s.view.ApprovedBy, s.view.Approver = identity.NewUserID(), room.Named{Handle: "ann", Name: "Ann"}
	_, body = call(t, s, permission.ContextWrite, "POST", path+"/"+id.String()+"/approve", `{"base_version":3}`)
	if !reflect.DeepEqual(body["approved_by"], map[string]any{"handle": "ann", "name": "Ann"}) {
		t.Errorf("approved: %v", body)
	}
}

func TestWaiting(t *testing.T) {
	s := newStub()
	status, body := call(t, s, permission.RoomRead, "GET", "/context/proposals?limit=5", "")
	if status != 200 || s.doc != (contextdoc.Doc{Tenant: s.tenant}) || s.who != (room.Participant{User: s.user}) || s.asked != (query.Pagination{Limit: 5}) {
		t.Fatalf("%d %v, asked %+v", status, body, s)
	}
	want := map[string]any{
		"id": identity.ContextProposalID{}.String(), "section": "goal", "base_version": 3.0, "body": "text", "created_at": at,
		"author": s.wire()["author"], "room": map[string]any{"id": s.room.String(), "slug": "launch", "name": "Launch"},
	}
	if got := body["items"].([]any)[0]; !reflect.DeepEqual(got, want) {
		t.Errorf("waiting:\n got %v\nwant %v", got, want)
	}
	if status, _ := call(t, newStub(), permission.MessageSend, "GET", "/context/proposals", ""); status != 403 {
		t.Errorf("without permission: %d", status)
	}
}

func TestRefusals(t *testing.T) {
	path := "/rooms/" + identity.NewRoomID().String() + "/context/goal"
	status, body := call(t, newStub(), permission.ContextWrite, "PUT", path, `{"base_version":1,"body":"x"}`)
	details, _ := body["error"].(map[string]any)["details"].(map[string]any)
	if status != 409 || details["version"] != 2.0 {
		t.Errorf("conflict: %d %v", status, body)
	}
	for _, tc := range []struct {
		held         permission.Permission
		method, path string
		want         int
	}{
		{permission.ContextWrite, "PUT", path, 400},
		{permission.ContextWrite, "POST", path + "/revert", 400},
		{permission.RoomRead, "GET", path + "/versions?limit=0", 400},
		{permission.RoomRead, "GET", path + "/versions/latest", 404},
	} {
		if status, _ := call(t, newStub(), tc.held, tc.method, tc.path, "{"); status != tc.want {
			t.Errorf("%s %s: %d, want %d", tc.method, tc.path, status, tc.want)
		}
	}
}
