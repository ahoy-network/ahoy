package botpageweb

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/panel"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/coder/websocket"
)

// panels is one panel, "today", that ann sees.
type panels struct {
	panel.Queries
	w *town
}

func (p panels) See(_ context.Context, _ identity.TenantID, user identity.UserID, in identity.RoomID, ref panel.Ref) (panel.Viewer, error) {
	if !p.w.shown.Load() || user != *p.w.owner.Load() || in != p.w.room || ref != (panel.Ref{Source: identity.NoticeSourceOf(p.w.bot), Page: "today"}) {
		return panel.Viewer{}, missing
	}
	return panel.Viewer{User: user, Name: "Añn\r\n😀", Room: in, Slug: "sales", Role: room.RoleMember}, nil
}

func (p panels) Shown(_ context.Context, _ identity.TenantID, ref panel.Ref) (bool, error) {
	return p.w.shown.Load() && ref.Page == "today", nil
}

func (r *rig) token() string {
	r.t.Helper()
	seen, err := r.svc.Show(r.t.Context(), r.tenant, r.ann, r.room, panel.Ref{Source: identity.NoticeSourceOf(r.bot), Page: "today"})
	if err != nil || seen.Address != r.site.Address(r.at("today", 1))+"/" || seen.Viewer.User != r.ann {
		r.t.Fatalf("%+v %v", seen, err)
	}
	return seen.Token
}

func TestAPanelKnowsWhoLooksFromAhoyAlone(t *testing.T) {
	r := newRig(t)
	r.shown.Store(true)
	host, token := r.host("today", 1), r.token()
	viewer := func(header ...string) string {
		t.Helper()
		res, body := r.do("GET", host, "/api", "", header...)
		var got map[string]string
		if err := json.Unmarshal([]byte(body), &got); err != nil || res.StatusCode != http.StatusOK {
			t.Fatal(res.StatusCode, body)
		}
		if got["token"] != "" {
			t.Error("the connector got the token")
		}
		return got["viewer"]
	}
	var who struct {
		ID, Name, Role string
		Guest          bool
		Channel        struct{ ID, Name string }
	}
	said := viewer("Ahoy-Panel", token, "Ahoy-Viewer", "forged", "Ahoy_Viewer", "forged")
	if err := json.Unmarshal([]byte(said), &who); err != nil || who.ID != r.ann.String() || who.Name != "Añn\r\n😀" || who.Role != "member" || who.Channel.Name != "sales" || who.Channel.ID != r.room.String() {
		t.Errorf("%s: %+v %v", said, who, err)
	}
	for _, name := range []string{"Ahoy-Viewer", "ahoy_viewer", "Ahoy_Viewer"} {
		if got := viewer(name, "forged"); got != "" {
			t.Errorf("the browser said who looks with %s: %q", name, got)
		}
	}
}

func TestATokenIsOfOnePanelAndEnds(t *testing.T) {
	r := newRig(t)
	r.shown.Store(true)
	host, token := r.host("today", 1), r.token()
	status := func(token string) int {
		t.Helper()
		res, _ := r.do("GET", host, "/", "", "Ahoy-Panel", token)
		if (res.StatusCode == http.StatusUnauthorized) != (res.Header.Get("Ahoy-Panel") != "") {
			t.Error("the script cannot tell who refused it")
		}
		return res.StatusCode
	}
	_, pass, err := r.svc.Open(t.Context(), r.tenant, r.ann, r.at("chrome", 1))
	if err != nil {
		t.Fatal(err)
	}
	for name, x := range map[string]string{"nonsense": "x", "a pass": pass} {
		if got := status(x); got != http.StatusUnauthorized {
			t.Errorf("%s: %d", name, got)
		}
	}
	if res, _ := r.do("POST", r.host("chrome", 1), "/.ahoy/enter", "pass="+token); res.StatusCode != http.StatusForbidden {
		t.Errorf("a token opened a page of the owner: %d", res.StatusCode)
	}
	if res, _ := r.do("GET", r.host("chrome", 1), "/", "", "Cookie", "ahoy_page="+token); res.StatusCode != http.StatusForbidden {
		t.Errorf("a token is not a visit: %d", res.StatusCode)
	}
	if _, _, err := r.svc.Open(t.Context(), r.tenant, r.ann, r.at("today", 1)); err == nil {
		t.Error("a panel opened as a page of the owner")
	}
	if res, _ := r.do("POST", host, "/", "x=1"); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("a change by nobody: %d", res.StatusCode)
	}
	if got := status(token); got != http.StatusOK {
		t.Fatal(got)
	}
	r.svc.WithClock(func() time.Time { return time.Now().Add(6 * time.Minute) })
	if got := status(token); got != http.StatusUnauthorized {
		t.Errorf("it ended: %d", got)
	}
	r.svc.WithClock(time.Now)
	bob := identity.NewUserID()
	r.owner.Store(&bob)
	if got := status(token); got != http.StatusUnauthorized {
		t.Errorf("they do not see it any more: %d", got)
	}
	r.shown.Store(false)
	if got := status(""); got != http.StatusNotFound {
		t.Errorf("hidden: %d", got)
	}
}

// The address of a page stays when another version of the package changes who it
// is for, so what was given for one must not serve for the other.
func TestWhatOpensAPageOfTheOwnerOpensNoPanel(t *testing.T) {
	r := newRig(t)
	r.shown.Store(true)
	host, token := r.host("today", 1), r.token()

	r.owners.Store(true)
	_, pass, err := r.svc.Open(t.Context(), r.tenant, r.ann, r.at("today", 1))
	if err != nil {
		t.Fatal(err)
	}
	res, _ := r.do("POST", host, "/.ahoy/enter", "pass="+pass)
	visit, ok := strings.CutPrefix(strings.Split(res.Header.Get("Set-Cookie"), ";")[0], "ahoy_page=")
	if res.StatusCode != http.StatusSeeOther || !ok {
		t.Fatal(res.StatusCode, res.Header)
	}
	if res, _ := r.do("POST", host, "/.ahoy/enter", "pass="+token); res.StatusCode != http.StatusForbidden {
		t.Errorf("the token of a panel is a pass: %d", res.StatusCode)
	}
	if res, _ := r.do("GET", host, "/", "", "Cookie", "ahoy_page="+token); res.StatusCode != http.StatusForbidden {
		t.Errorf("the token of a panel is a visit: %d", res.StatusCode)
	}

	r.owners.Store(false)
	for name, x := range map[string]string{"a pass": pass, "a visit": visit} {
		if res, _ := r.do("GET", host, "/", "", "Ahoy-Panel", x); res.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s says who looks at a panel: %d", name, res.StatusCode)
		}
	}
}

func TestOnlyAhoyHasAPanelInside(t *testing.T) {
	r := newRig(t)
	r.shown.Store(true)
	host := r.host("today", 1)
	res, _ := r.do("GET", host, "/", "", "Sec-Fetch-Site", "cross-site", "Sec-Fetch-Dest", "iframe")
	if got := res.Header.Values("Content-Security-Policy"); res.StatusCode != http.StatusOK || len(got) != 2 || got[0] != "default-src 'self'" || got[1] != "frame-ancestors https://ahoy.test" {
		t.Errorf("%d %q", res.StatusCode, got)
	}
	res, body := r.do("GET", host, "/.ahoy/panel.js", "")
	if res.StatusCode != http.StatusOK || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/javascript") || !strings.Contains(body, `HOME = "https://ahoy.test"`) {
		t.Errorf("%d %v %.200s", res.StatusCode, res.Header, body)
	}
}

func TestWhatAPanelHasOpenEndsWhenItIsHidden(t *testing.T) {
	r := newRig(t)
	r.shown.Store(true)
	dial := func(header http.Header) (*websocket.Conn, error) {
		c, res, err := websocket.Dial(t.Context(), r.web.URL+"/ws", &websocket.DialOptions{Host: r.host("today", 1), HTTPHeader: header})
		if res != nil && res.Body != nil {
			_ = res.Body.Close()
		}
		return c, err
	}
	if _, err := dial(nil); err == nil {
		t.Error("it opened for nobody")
	}
	c, err := dial(http.Header{"Ahoy-Panel": {r.token()}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.CloseNow() }()
	if _, _, err := c.Read(t.Context()); err != nil {
		t.Fatal(err)
	}
	r.shown.Store(false)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for {
		if _, _, err := c.Read(ctx); err != nil {
			break
		}
	}
	if ctx.Err() != nil {
		t.Error("it goes on")
	}
}
