package roomhttp_test

import (
	"fmt"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/permission"
)

func TestInvitations(t *testing.T) {
	a := newAPI(t)
	id := a.must(201, "ann", "POST", "/rooms", `{"slug":"launch","name":"Launch","visibility":"private"}`)["id"].(string)
	path := "/rooms/" + id + "/invitations"

	link := a.must(201, "ann", "POST", path+"/link", `{"role":"observer","days":1,"max_uses":5}`)
	token, _ := link["token"].(string)
	if token == "" || link["kind"] != "link" || link["role"] != "observer" || link["invited_by"] != "ann" || link["max_uses"] != 5.0 {
		t.Fatalf("link: %v", link)
	}
	email := a.must(201, "ann", "POST", path+"/email", `{"email":"new@acme.test"}`)
	if email["token"] == "" || email["delivery"] != "skipped" || email["email"] != "new@acme.test" || email["role"] != "member" {
		t.Fatalf("email: %v", email)
	}
	again := a.must(200, "ann", "POST", fmt.Sprintf("%s/%s/renew", path, email["id"]), "")
	if again["id"] != email["id"] || again["token"] == "" || again["token"] == email["token"] {
		t.Fatalf("renewed: %v", again)
	}
	a.must(404, "ann", "POST", path+"/nope/renew", "")
	items := a.must(200, "ann", "GET", path, "")["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("open: %v", items)
	}
	for _, i := range items {
		if _, shown := i.(map[string]any)["token"]; shown {
			t.Fatalf("a token is shown once: %v", i)
		}
	}
	a.must(404, "bob", "GET", path, "")

	room := a.must(200, "bob", "POST", "/invitations/redeem", fmt.Sprintf(`{"token":%q}`, token))
	if room["id"] != id || room["role"] != "observer" {
		t.Fatalf("entered: %v", room)
	}
	a.must(403, "bob", "GET", path, "")
	a.must(404, "bob", "POST", "/invitations/redeem", `{"token":"x"}`)
	a.must(400, "ann", "POST", path+"/link", `{"role":"owner"}`)
	a.must(400, "ann", "POST", path+"/link", `{`)
	a.must(204, "ann", "DELETE", fmt.Sprintf("%s/%s", path, email["id"]), "")
	a.must(404, "ann", "DELETE", path+"/nope", "")
	if items := a.must(200, "ann", "GET", path, "")["items"].([]any); len(items) != 1 {
		t.Fatalf("after revoking: %v", items)
	}
}

func TestOwnerlessRooms(t *testing.T) {
	a := newAPI(t)
	id := a.must(201, "ann", "POST", "/rooms", `{"slug":"launch","name":"Launch","visibility":"private"}`)["id"].(string)
	list := func() []any { return a.must(200, "bob", "GET", "/admin/rooms/ownerless", "")["items"].([]any) }
	if got := list(); len(got) != 0 {
		t.Fatalf("with its owner: %v", got)
	}
	a.must(404, "bob", "DELETE", "/admin/rooms/"+id, "")
	a.team.Remove(a.users["ann"])
	got := list()
	if len(got) != 1 || got[0].(map[string]any)["owner"].(map[string]any)["handle"] != "ann" {
		t.Fatalf("ownerless: %v", got)
	}
	a.must(404, "bob", "POST", "/admin/rooms/"+id+"/transfer", `{"member_id":"66666666-6666-4666-8666-666666666666"}`)
	a.must(204, "bob", "DELETE", "/admin/rooms/"+id, "")
}

// TestInvitationGuards: each route asks for the permission of the team that
// covers it, and no other.
func TestInvitationGuards(t *testing.T) {
	a := newAPI(t)
	id := a.must(201, "ann", "POST", "/rooms", `{"slug":"launch","name":"Launch"}`)["id"].(string)
	for _, tc := range []struct {
		method, path string
		needs        permission.Permission
	}{
		{"GET", "/rooms/" + id + "/invitations", permission.RoomWrite},
		{"POST", "/rooms/" + id + "/invitations/link", permission.RoomWrite},
		{"POST", "/rooms/" + id + "/invitations/email", permission.PeopleInvite},
		{"POST", "/rooms/" + id + "/invitations/" + id + "/renew", permission.PeopleInvite},
		{"DELETE", "/rooms/" + id + "/invitations/" + id, permission.RoomWrite},
		{"POST", "/invitations/redeem", permission.RoomRead},
		{"GET", "/admin/rooms/ownerless", permission.RoomAdmin},
		{"POST", "/admin/rooms/" + id + "/transfer", permission.RoomAdmin},
		{"DELETE", "/admin/rooms/" + id, permission.RoomAdmin},
	} {
		held := ""
		for _, p := range permission.All() {
			if p != tc.needs {
				held += string(p) + " "
			}
		}
		if got, _ := a.call("ann", tc.method, tc.path, `{}`, "X-Permissions", held); got != 403 {
			t.Errorf("%s %s without %s: %d", tc.method, tc.path, tc.needs, got)
		}
		if got, _ := a.call("ann", tc.method, tc.path, `{}`, "X-Permissions", string(tc.needs)); got == 403 {
			t.Errorf("%s %s with %s is refused", tc.method, tc.path, tc.needs)
		}
	}
}
