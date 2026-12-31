package bottooloauth

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/bottool"
)

// service is an MCP server where people sign in.
type service struct {
	*httptest.Server
	old      bool   // from before it said where people sign in
	open     bool   // it also works without
	resource string // what it says it is
	issuer   string
	doc      map[string]any
	token    func(w http.ResponseWriter, r *http.Request)
	asked    map[string]any
}

func newService(t *testing.T) *service {
	t.Helper()
	s := &service{doc: map[string]any{}}
	mux := http.NewServeMux()
	send := func(w http.ResponseWriter, what any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(what)
	}
	mux.HandleFunc("POST /mcp", func(w http.ResponseWriter, _ *http.Request) {
		if s.open {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("data: {}\n\n"))
			return
		}
		challenge := `Bearer realm="OAuth", scope="read write"`
		if !s.old {
			challenge = `Bearer resource_metadata="` + s.URL + `/about", scope="read write"`
		}
		w.Header().Set("WWW-Authenticate", challenge)
		w.WriteHeader(http.StatusUnauthorized)
	})
	mux.HandleFunc("GET /about", func(w http.ResponseWriter, r *http.Request) {
		if s.old {
			http.NotFound(w, r)
			return
		}
		send(w, map[string]any{"resource": s.resource, "authorization_servers": []string{s.issuer}, "scopes_supported": []string{"other"}})
	})
	about := func(w http.ResponseWriter, _ *http.Request) { send(w, s.doc) }
	mux.HandleFunc("GET /.well-known/oauth-authorization-server/id", about)
	mux.HandleFunc("GET /.well-known/oauth-authorization-server", about)
	mux.HandleFunc("POST /register", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&s.asked)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"client_id":"abc","client_secret":"unused","token_endpoint_auth_method":"none"}`))
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) { s.token(w, r) })
	s.Server = httptest.NewServer(mux)
	t.Cleanup(s.Close)
	s.resource, s.issuer = s.URL+"/mcp", s.URL+"/id"
	s.doc = map[string]any{
		"issuer": s.issuer, "authorization_endpoint": s.URL + "/authorize", "token_endpoint": s.URL + "/token", "registration_endpoint": s.URL + "/register",
		"code_challenge_methods_supported": []string{"S256"}, "scopes_supported": []string{"read", "offline_access"}, "authorization_response_iss_parameter_supported": true,
	}
	return s
}

func (s *service) find(t *testing.T) (bottool.Realm, error) {
	t.Helper()
	return New(true).Find(t.Context(), s.URL+"/mcp")
}

func TestFindsWherePeopleSignIn(t *testing.T) {
	s := newService(t)
	r, err := s.find(t)
	if err != nil {
		t.Fatal(err)
	}
	if r.Issuer != s.issuer || r.Token != s.URL+"/token" || r.Register != s.URL+"/register" || r.Resource != s.URL+"/mcp" || !r.SaysWho {
		t.Errorf("found %+v", r)
	}
	if !slices.Equal(r.Scopes, []string{"read", "write", "offline_access"}) {
		t.Errorf("asks for %v", r.Scopes)
	}

	s.old, s.issuer = true, s.URL
	s.doc["issuer"] = s.URL
	if r, err = s.find(t); err != nil || r.Issuer != s.URL || r.Resource != s.URL+"/mcp" {
		t.Errorf("one from before: %+v, %v", r, err)
	}
	s.open = true
	if _, err = s.find(t); !errors.Is(err, bottool.ErrNoSignIn) {
		t.Errorf("one that needs nothing: %v", err)
	}
}

func TestDoesNotTrustWhatIsSaidOfWhereToSignIn(t *testing.T) {
	for name, change := range map[string]func(*service){
		"another issuer":         func(s *service) { s.doc["issuer"] = "https://other.test" },
		"no PKCE":                func(s *service) { delete(s.doc, "code_challenge_methods_supported") },
		"a page without https":   func(s *service) { s.doc["authorization_endpoint"] = "http://example.com/a" },
		"a page that is a code":  func(s *service) { s.doc["authorization_endpoint"] = "javascript:alert(1)" },
		"tokens elsewhere":       func(s *service) { s.doc["token_endpoint"] = "http://example.com/t" },
		"the access of another":  func(s *service) { s.resource = "https://mcp.notion.com/mcp" },
		"an issuer without http": func(s *service) { s.issuer = "file:///etc/passwd" },
	} {
		t.Run(name, func(t *testing.T) {
			s := newService(t)
			change(s)
			if r, err := s.find(t); !errors.Is(err, bottool.ErrNoSignIn) {
				t.Errorf("found %+v, %v", r, err)
			}
		})
	}
}

func TestOnlyCallsPublicAddresses(t *testing.T) {
	s := newService(t)
	if _, err := New(false).Find(t.Context(), s.URL+"/mcp"); err == nil {
		t.Error("it calls an address without https")
	}
	secure := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(secure.Close)
	if _, err := New(false).Find(t.Context(), secure.URL+"/mcp"); err == nil || !strings.Contains(err.Error(), "not public") {
		t.Errorf("it calls this machine: %v", err)
	}
	for _, ip := range []string{"127.0.0.1", "10.0.0.8", "172.17.0.1", "192.168.1.1", "169.254.169.254", "100.64.0.1", "0.0.0.0", "224.0.0.1", "255.255.255.255", "::1", "::", "fe80::1", "fd00::1", "64:ff9b::a9fe:a9fe", "2002:7f00:1::", "::7f00:1"} {
		if public(netip.MustParseAddr(ip).Unmap()) {
			t.Errorf("%s is public", ip)
		}
	}
	for _, ip := range []string{"1.1.1.1", "13.220.6.23", "2606:4700:4700::1111"} {
		if !public(netip.MustParseAddr(ip)) {
			t.Errorf("%s is not public", ip)
		}
	}
}

func TestDoesNotFollowRedirects(t *testing.T) {
	reached := false
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	t.Cleanup(other.Close)
	s := newService(t)
	s.token = func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	}
	if _, err := New(true).Renew(t.Context(), bottool.Grant{Token: s.URL + "/token", Refresh: "r"}); err == nil || reached {
		t.Errorf("it followed it: %v", err)
	}
}

func TestIntroducesItself(t *testing.T) {
	s := newService(t)
	r, err := s.find(t)
	if err != nil {
		t.Fatal(err)
	}
	app, err := New(true).Introduce(t.Context(), r, "https://ahoy.test/back")
	if err != nil || app.ID != "abc" || app.Secret != "" || app.Method != bottool.MethodNone {
		t.Fatalf("it is %+v, %v", app, err)
	}
	if s.asked["client_name"] != "Ahoy" || s.asked["token_endpoint_auth_method"] != "none" || s.asked["scope"] != "read write offline_access" {
		t.Errorf("it said %v", s.asked)
	}
}

func TestChangesACodeForAnAccessAndRenewsIt(t *testing.T) {
	s := newService(t)
	var form url.Values
	var header, answer string
	s.token = func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		form, header = r.PostForm, r.Header.Get("Authorization")
		_, _ = w.Write([]byte(answer))
	}
	c := New(true)
	a := bottool.Attempt{Verifier: "v", Token: s.URL + "/token", Resource: s.URL + "/mcp", App: bottool.App{ID: "id", Secret: "s&s", Method: bottool.MethodPost}}
	answer = `{"access_token":"a1","refresh_token":"r1","token_type":"bearer","expires_in":3600}`
	g, err := c.Enter(t.Context(), a, "code", "https://ahoy.test/back")
	if err != nil || g.Access != "a1" || g.Refresh != "r1" || g.RenewAt.Sub(g.At).Minutes() != 55 {
		t.Fatalf("it got %+v, %v", g, err)
	}
	if form.Get("code_verifier") != "v" || form.Get("resource") != a.Resource || form.Get("client_secret") != "s&s" || header != "" {
		t.Errorf("it sent %v", form)
	}

	// One that is not told again stays.
	answer = `{"access_token":"a2","expires_in":"60"}`
	g.App.Method = bottool.MethodBasic
	if g, err = c.Renew(t.Context(), g); err != nil || g.Access != "a2" || g.Refresh != "r1" || g.RenewAt.Sub(g.At).Seconds() != 30 {
		t.Fatalf("it got %+v, %v", g, err)
	}
	if form.Get("refresh_token") != "r1" || form.Has("client_secret") || header != "Basic "+base64.StdEncoding.EncodeToString([]byte("id:s%26s")) {
		t.Errorf("it sent %v and %q", form, header)
	}

	answer = `{"access_token":"a3"}`
	if g, err = c.Renew(t.Context(), g); err != nil || !g.RenewAt.IsZero() {
		t.Errorf("one without an end: %+v, %v", g, err)
	}
	for answer, over := range map[string]bool{
		`{"error":"invalid_grant"}`: true, `{"error":"temporarily_unavailable"}`: false, `<html>`: false, `{}`: false,
		`{"access_token":"a\r\nX: y"}`: false, `{"access_token":"a","token_type":"mac"}`: false,
	} {
		s.token = func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(answer)) }
		if _, err := c.Renew(t.Context(), g); err == nil || errors.Is(err, bottool.ErrOver) != over {
			t.Errorf("%s: %v", answer, err)
		}
	}
}
