package botpageweb

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/botpack"
	"github.com/ahoy-network/ahoy/server/internal/botpage/botpagesvc"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/secretbox"
	"github.com/coder/websocket"
)

// town is a bot with a page for its person in charge and a public one.
type town struct {
	botpack.Queries
	tenant identity.TenantID
	bot    identity.ProgramID
	owner  atomic.Pointer[identity.UserID]
	public atomic.Bool
	shown  atomic.Bool // the panel
	owners atomic.Bool // the panel is a page of the owner, as in another version of the package
	room   identity.RoomID
	server *httptest.Server
	dialed atomic.Pointer[string]
}

var missing = errx.NotFound("not here")

func (w *town) TenantOf(_ context.Context, id identity.ProgramID) (identity.TenantID, error) {
	if id != w.bot {
		return identity.TenantID{}, missing
	}
	return w.tenant, nil
}

func (w *town) today() botpack.Access {
	if w.owners.Load() {
		return botpack.AccessOwner
	}
	return botpack.AccessChannel
}

func (w *town) Of(_ context.Context, tenant identity.TenantID, id identity.ProgramID) (botpack.Setup, error) {
	if id != w.bot || tenant != w.tenant {
		return botpack.Setup{}, missing
	}
	return botpack.Setup{Tenant: w.tenant, Program: w.bot, Environments: 2, Published: map[string]bool{"links": w.public.Load()}, Manifest: botpack.Manifest{Pages: []botpack.Page{
		{ID: "chrome", Port: 6080, Path: "/vnc.html?resize=scale", Access: botpack.AccessOwner}, {ID: "links", Port: 8000, Path: "/", Access: botpack.AccessPublic},
		{ID: "today", Port: 3000, Path: "/", Access: w.today()},
		{ID: "orders", Port: 3001, Path: "/all", Access: botpack.AccessOwner, Beside: botpack.Beside{Mode: botpack.BesideShared}},
	}}}, nil
}

type programs struct{ w *town }

func (s programs) Get(_ context.Context, tenant identity.TenantID, owner identity.UserID, id identity.ProgramID) (botpack.Program, error) {
	if tenant != s.w.tenant || id != s.w.bot || owner != *s.w.owner.Load() {
		return botpack.Program{}, missing
	}
	return botpack.Program{ID: id}, nil
}

func (s programs) Look(_ context.Context, _ identity.TenantID, ids []identity.ProgramID) (map[identity.ProgramID]botpack.Program, error) {
	return map[identity.ProgramID]botpack.Program{ids[0]: {ID: ids[0]}}, nil
}

func (w *town) Dial(ctx context.Context, _ identity.TenantID, id identity.ProgramID, place, port int) (net.Conn, error) {
	to := fmt.Sprintf("%s %d %d", id, place, port)
	w.dialed.Store(&to)
	return (&net.Dialer{}).DialContext(ctx, "tcp", w.server.Listener.Addr().String())
}

type rig struct {
	*town
	t    *testing.T
	svc  *botpagesvc.Service
	site botpack.Site
	web  *httptest.Server
	ann  identity.UserID
}

func newRig(t *testing.T) *rig { t.Helper(); return newRigAt(t, "http://*.bots.test") }

func newRigAt(t *testing.T, pages string) *rig {
	t.Helper()
	site, err := botpack.NewSite(pages)
	if err != nil {
		t.Fatal(err)
	}
	box, err := secretbox.New(strings.Repeat("k", 32))
	if err != nil {
		t.Fatal(err)
	}
	w := &town{tenant: identity.NewTenantID(), bot: identity.ProgramOf(identity.NewWorkspaceID()), room: identity.NewRoomID()}
	r := &rig{town: w, t: t, site: site, ann: identity.NewUserID()}
	w.owner.Store(&r.ann)
	// The bot says what it got, or talks over a WebSocket.
	w.server = httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, in *http.Request) {
		if in.URL.Path == "/ws" {
			c, err := websocket.Accept(out, in, nil)
			if err != nil {
				return
			}
			c.CloseRead(in.Context())
			for in.Context().Err() == nil {
				if c.Write(in.Context(), websocket.MessageText, []byte("tick")) != nil {
					return
				}
				time.Sleep(5 * time.Millisecond)
			}
			return
		}
		out.Header().Set("Content-Security-Policy", "default-src 'self'")
		_ = json.NewEncoder(out).Encode(map[string]string{
			"viewer": in.Header.Get("Ahoy-Viewer") + in.Header.Get("Ahoy_Viewer"), "token": in.Header.Get("Ahoy-Panel"),
			"host": in.Host, "cookie": in.Header.Get("Cookie"), "path": in.URL.RequestURI(), "proto": in.Header.Get("X-Forwarded-Proto")})
	}))
	t.Cleanup(w.server.Close)
	r.svc = botpagesvc.New(w, programs{w: w}, panels{w: w}, site, box)
	h := New(r.svc, r.svc, w, site, "https://ahoy.test", slog.New(slog.DiscardHandler))
	h.every = 20 * time.Millisecond
	r.web = httptest.NewServer(h)
	t.Cleanup(r.web.Close)
	return r
}

func (r *rig) at(page string, place int) botpack.PlacePage {
	return botpack.PlacePage{Program: r.bot, Page: page, Place: place}
}

func (r *rig) host(page string, place int) string {
	_, host, _ := strings.Cut(r.site.Address(r.at(page, place)), "://")
	return host
}

func (r *rig) do(method, host, path, body string, header ...string) (*http.Response, string) {
	r.t.Helper()
	req, err := http.NewRequestWithContext(r.t.Context(), method, r.web.URL+path, strings.NewReader(body))
	if err != nil {
		r.t.Fatal(err)
	}
	req.Host = host
	if body != "" {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for i := 0; i < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	hc := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := hc.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, _ := io.ReadAll(res.Body)
	return res, string(raw)
}

// enter opens the first chrome as ann, and returns the cookie.
func (r *rig) enter() string {
	r.t.Helper()
	address, pass, err := r.svc.Open(r.t.Context(), r.tenant, r.ann, r.at("chrome", 1))
	if err != nil || address != r.site.Address(r.at("chrome", 1)) {
		r.t.Fatal(address, err)
	}
	res, _ := r.do("POST", r.host("chrome", 1), "/.ahoy/enter", url.Values{"pass": {pass}}.Encode(), "Origin", "https://ahoy.test")
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/vnc.html?resize=scale" || len(res.Cookies()) != 1 || !res.Cookies()[0].HttpOnly {
		r.t.Fatalf("%d %v", res.StatusCode, res.Header)
	}
	return res.Cookies()[0].Name + "=" + res.Cookies()[0].Value
}

func TestOnlyWhoIsInChargeGetsIn(t *testing.T) {
	r := newRig(t)
	status := func(page string, place int, header ...string) int {
		res, _ := r.do("GET", r.host(page, place), "/", "", header...)
		return res.StatusCode
	}
	if got := status("chrome", 1); got != http.StatusForbidden {
		t.Errorf("without a visit: %d", got)
	}
	if _, _, err := r.svc.Open(t.Context(), r.tenant, identity.NewUserID(), r.at("chrome", 1)); err == nil {
		t.Error("someone else opened it")
	}
	cookie := r.enter()
	res, body := r.do("GET", r.host("chrome", 1), "/a?b=1", "", "Cookie", "mine=1; "+cookie+"; other=2")
	var got map[string]string
	if err := json.Unmarshal([]byte(body), &got); err != nil || res.StatusCode != http.StatusOK {
		t.Fatal(res.StatusCode, body)
	}
	if got["cookie"] != "mine=1; other=2" || got["host"] != r.host("chrome", 1) || got["path"] != "/a?b=1" || got["proto"] != "http" {
		t.Errorf("the bot got %v", got)
	}
	if kept := res.Header.Get("Cache-Control"); kept != "private, no-cache" {
		t.Errorf("it may be kept: %q", kept)
	}
	if to := *r.dialed.Load(); to != r.bot.String()+" 1 6080" {
		t.Errorf("it reached %s", to)
	}
	own := r.site.Address(r.at("chrome", 1))
	for name, c := range map[string]struct {
		want   int
		header []string
	}{
		"its own script":            {200, []string{"Origin", own, "Sec-Fetch-Site", "same-origin"}},
		"a tab from elsewhere":      {200, []string{"Sec-Fetch-Site", "cross-site", "Sec-Fetch-Mode", "navigate", "Sec-Fetch-Dest", "document"}},
		"the script of another bot": {403, []string{"Origin", r.site.Address(r.at("links", 1)), "Sec-Fetch-Site", "same-site"}},
		"a frame in another bot":    {403, []string{"Sec-Fetch-Site", "same-site", "Sec-Fetch-Mode", "navigate", "Sec-Fetch-Dest", "iframe"}},
		"an image in another bot":   {403, []string{"Sec-Fetch-Site", "same-site", "Sec-Fetch-Mode", "no-cors", "Sec-Fetch-Dest", "image"}},
	} {
		if got := status("chrome", 1, append(c.header, "Cookie", cookie)...); got != c.want {
			t.Errorf("%s: %d", name, got)
		}
	}
	if got := status("chrome", 2, "Cookie", cookie); got != http.StatusForbidden {
		t.Errorf("the visit serves for another environment: %d", got)
	}
	_, pass, err := r.svc.Open(t.Context(), r.tenant, r.ann, r.at("chrome", 1))
	if err != nil {
		t.Fatal(err)
	}
	name, visit, _ := strings.Cut(cookie, "=")
	if got := status("chrome", 1, "Cookie", name+"="+pass); got != http.StatusForbidden {
		t.Errorf("a pass is not a visit: %d", got)
	}
	if res, _ := r.do("POST", r.host("chrome", 1), "/.ahoy/enter", "pass="+visit); res.StatusCode != http.StatusForbidden {
		t.Errorf("a visit is not a pass: %d", res.StatusCode)
	}
	if res, _ := r.do("POST", r.host("chrome", 2), "/.ahoy/enter", "pass="+pass); res.StatusCode != http.StatusForbidden {
		t.Errorf("a pass for another page: %d", res.StatusCode)
	}
	r.svc.WithClock(func() time.Time { return time.Now().Add(2 * time.Minute) })
	if res, _ := r.do("POST", r.host("chrome", 1), "/.ahoy/enter", "pass="+pass); res.StatusCode != http.StatusForbidden {
		t.Errorf("a pass that ended: %d", res.StatusCode)
	}
	if got := status("chrome", 1, "Cookie", cookie); got != http.StatusOK {
		t.Errorf("a visit lasts longer: %d", got)
	}
	bob := identity.NewUserID()
	r.owner.Store(&bob)
	if got := status("chrome", 1, "Cookie", cookie); got != http.StatusForbidden {
		t.Errorf("the bot is of someone else now: %d", got)
	}
}

func TestAPageBesideTheConversation(t *testing.T) {
	r := newRigAt(t, "https://*.bots.test")
	frame := func(site string, more ...string) []string {
		return append([]string{"Sec-Fetch-Site", site, "Sec-Fetch-Mode", "navigate", "Sec-Fetch-Dest", "iframe"}, more...)
	}
	fromAhoy, fromItself := frame("cross-site"), frame("same-origin")
	enter := func(page string, header ...string) *http.Cookie {
		t.Helper()
		_, pass, err := r.svc.Open(t.Context(), r.tenant, r.ann, r.at(page, 1))
		if err != nil {
			t.Fatal(err)
		}
		res, body := r.do("POST", r.host(page, 1), "/.ahoy/enter", url.Values{"pass": {pass}}.Encode(), append(header, "Origin", "https://ahoy.test")...)
		if len(res.Cookies()) != 1 {
			t.Fatalf("%d %v", res.StatusCode, res.Header)
		}
		// In the frame the page goes on by itself, and is not sent there by Ahoy.
		if inside := page == "orders" && len(header) > 0; inside != (res.StatusCode == http.StatusOK) || inside != strings.Contains(body, "0;url=/all") {
			t.Errorf("%s: %d %s", page, res.StatusCode, body)
		}
		return res.Cookies()[0]
	}
	// Only inside of Ahoy, and only for a page that is shown there.
	c := enter("orders", fromAhoy...)
	if !c.Partitioned || c.SameSite != http.SameSiteNoneMode || !c.Secure || !c.HttpOnly || c.Name != "__Host-ahoy_page" {
		t.Errorf("in the frame: %+v", c)
	}
	for name, other := range map[string]*http.Cookie{"in a tab": enter("orders"), "a page that is not": enter("chrome", fromAhoy...)} {
		if other.Partitioned || other.SameSite != http.SameSiteLaxMode {
			t.Errorf("%s: %+v", name, other)
		}
	}
	cookie := []string{"Cookie", c.Name + "=" + c.Value}
	res, _ := r.do("GET", r.host("orders", 1), "/all", "", frame("same-origin", cookie...)...)
	if got := res.Header.Values("Content-Security-Policy"); res.StatusCode != http.StatusOK || len(got) != 2 || got[1] != "frame-ancestors https://ahoy.test" {
		t.Errorf("%d %q", res.StatusCode, got)
	}
	if res, body := r.do("GET", r.host("orders", 1), "/all", "", fromItself...); res.StatusCode != http.StatusForbidden || !strings.Contains(body, "another tab") {
		t.Errorf("a browser that keeps no cookie there: %d %s", res.StatusCode, body)
	}
	if res, _ := r.do("GET", r.host("orders", 1), "/all", "", "Origin", r.site.Address(r.at("links", 1)), "Cookie", c.Name+"="+c.Value); res.StatusCode != http.StatusForbidden {
		t.Errorf("the script of another bot: %d", res.StatusCode)
	}
	// A frame that the page of another bot makes carries the cookie too. From
	// inside of one more that is sandboxed, it says that it is of another site.
	for _, site := range []string{"same-site", "cross-site"} {
		if res, _ := r.do("GET", r.host("orders", 1), "/all", "", frame(site, cookie...)...); res.StatusCode != http.StatusForbidden {
			t.Errorf("a frame of another bot, %s: %d", site, res.StatusCode)
		}
	}
	bob := identity.NewUserID()
	r.owner.Store(&bob)
	if res, _ := r.do("GET", r.host("orders", 1), "/all", "", frame("same-origin", cookie...)...); res.StatusCode != http.StatusForbidden {
		t.Errorf("the bot is of someone else now: %d", res.StatusCode)
	}
}

func TestAPublicPageIsForEveryoneWhileItIsOn(t *testing.T) {
	r := newRig(t)
	status := func(host string) int {
		res, _ := r.do("GET", host, "/", "", "Origin", "https://elsewhere.test")
		return res.StatusCode
	}
	if got := status(r.host("links", 1)); got != http.StatusNotFound {
		t.Errorf("off: %d", got)
	}
	r.public.Store(true)
	if got := status(r.host("links", 2)); got != http.StatusOK {
		t.Errorf("on: %d", got)
	}
	if res, _ := r.do("GET", r.host("links", 2), "/", ""); res.Header.Get("Cache-Control") != "" {
		t.Error("the bot decides what is kept of a public page")
	}
	for _, host := range []string{r.host("links", 3), r.host("other", 1), "bots.test", "ahoy.test", strings.Replace(r.host("links", 1), "-1-", "-1-0", 1)} {
		if got := status(host); got != http.StatusNotFound {
			t.Errorf("%s: %d", host, got)
		}
	}
	r.server.Close()
	if got := status(r.host("links", 2)); got != http.StatusBadGateway {
		t.Errorf("a bot that is off: %d", got)
	}
}

func TestWhatLastsEndsWithTheVisit(t *testing.T) {
	r := newRig(t)
	cookie := r.enter()
	c, res, err := websocket.Dial(t.Context(), r.web.URL+"/ws", &websocket.DialOptions{Host: r.host("chrome", 1), HTTPHeader: http.Header{"Cookie": {cookie}}})
	if res != nil && res.Body != nil {
		defer func() { _ = res.Body.Close() }()
	}
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.CloseNow() }()
	for range 20 { // longer than what it takes to look again
		if _, got, err := c.Read(t.Context()); err != nil || string(got) != "tick" {
			t.Fatalf("%q %v", got, err)
		}
	}
	bob := identity.NewUserID()
	r.owner.Store(&bob)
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

func TestACertificateIsOnlyForAPageThatIsOn(t *testing.T) {
	r := newRig(t)
	ask := func(host, domain string) int {
		res, _ := r.do("GET", host, "/.ahoy/certificate?domain="+url.QueryEscape(domain), "")
		return res.StatusCode
	}
	const proxy = "127.0.0.1:8090"
	if got := ask(proxy, r.host("chrome", 2)); got != http.StatusNoContent {
		t.Errorf("a page: %d", got)
	}
	for _, domain := range []string{"", "bots.test", "ahoy.test", "www.bots.test", r.host("chrome", 3), r.host("links", 1)} {
		if got := ask(proxy, domain); got != http.StatusNotFound {
			t.Errorf("%q: %d", domain, got)
		}
	}
	r.public.Store(true)
	if got := ask(proxy, r.host("links", 1)); got != http.StatusNoContent {
		t.Errorf("a public page that is on: %d", got)
	}
	// Whoever comes through the proxy cannot ask.
	if got := ask("www.bots.test", r.host("chrome", 1)); got != http.StatusNotFound {
		t.Errorf("from outside: %d", got)
	}
}
