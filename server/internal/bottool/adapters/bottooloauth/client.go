// Package bottooloauth signs in to the tools of the bots, with OAuth as MCP uses
// it: RFC 9728 and 8414 to find where, 7591 to introduce Ahoy, and PKCE.
//
// The addresses come from whoever described a tool, so it only calls public ones
// over https, follows no redirect and reads little.
package bottooloauth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/bottool"
)

const (
	callLimit = 10 * time.Second
	// tokenLimit is longer: a service may have taken what is given once, and
	// then its answer is all there is.
	tokenLimit = 25 * time.Second
	maxAnswer  = 256 << 10
	maxURL     = 500
	maxToken   = 16 << 10
)

// Client implements bottool.Doors.
type Client struct {
	http  *http.Client
	local bool
	now   func() time.Time
}

var _ bottool.Doors = (*Client)(nil)

// New builds a client. With local it also calls this machine, without
// encryption: for an Ahoy that runs in the computer of whoever develops it.
func New(local bool) *Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		at, err := netip.ParseAddrPort(address)
		if err != nil {
			return err
		}
		if ip := at.Addr().Unmap(); public(ip) || local && ip.IsLoopback() {
			return nil
		}
		return errors.New("the address is not public")
	}}
	return &Client{
		local: local, now: func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) },
		http: &http.Client{
			Timeout: tokenLimit,
			// Without a proxy: it would be the one to choose where a name goes.
			Transport:     &http.Transport{DialContext: dialer.DialContext, TLSHandshakeTimeout: 5 * time.Second, MaxIdleConns: 10, IdleConnTimeout: 30 * time.Second, ForceAttemptHTTP2: true},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// reserved are ranges that netip does not tell apart and that are nobody's on
// the internet, or carry an address of another kind inside.
var reserved = func() []netip.Prefix {
	var out []netip.Prefix
	for _, p := range []string{
		"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4",
		"::/96", "64:ff9b::/96", "64:ff9b:1::/48", "100::/64", "2001::/23", "2001:db8::/32", "2002::/16", "fec0::/10",
	} {
		out = append(out, netip.MustParsePrefix(p))
	}
	return out
}()

func public(ip netip.Addr) bool {
	return ip.IsGlobalUnicast() && !ip.IsPrivate() && !slices.ContainsFunc(reserved, func(p netip.Prefix) bool { return p.Contains(ip) })
}

// allowed refuses an address that is not to be called, or opened in a browser.
func (c *Client) allowed(raw string) (*url.URL, error) {
	at, err := url.Parse(raw)
	if err != nil || at.Hostname() == "" || at.User != nil || at.Fragment != "" || len(raw) > maxURL {
		return nil, errors.New("an address is not valid")
	}
	ip, err := netip.ParseAddr(at.Hostname())
	here := c.local && (at.Hostname() == "localhost" || err == nil && ip.IsLoopback())
	if at.Scheme == "https" || at.Scheme == "http" && here {
		return at, nil
	}
	return nil, errors.New("an address does not start with https://")
}

type answer struct {
	status int
	header http.Header
	body   []byte
}

func (c *Client) call(ctx context.Context, method, to string, header map[string]string, body []byte) (answer, error) {
	if _, err := c.allowed(to); err != nil {
		return answer{}, err
	}
	req, err := http.NewRequestWithContext(ctx, method, to, bytes.NewReader(body))
	if err != nil {
		return answer{}, err
	}
	req.Header.Set("User-Agent", "ahoy-server")
	req.Header.Set("Accept", "application/json")
	for k, v := range header {
		req.Header.Set(k, v)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return answer{}, err
	}
	defer func() { _ = res.Body.Close() }()
	out := answer{status: res.StatusCode, header: res.Header}
	// The answer to hello may stay open. What matters of it is in its header.
	if strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
		return out, nil
	}
	out.body, err = io.ReadAll(io.LimitReader(res.Body, maxAnswer))
	return out, err
}

// document reads a JSON document, and reports false when it is not there.
func (c *Client) document(ctx context.Context, at string, into any) (bool, error) {
	a, err := c.call(ctx, http.MethodGet, at, nil, nil)
	if err != nil {
		return false, err
	}
	if a.status >= http.StatusInternalServerError || a.status == http.StatusTooManyRequests {
		return false, fmt.Errorf("it answered %d", a.status)
	}
	return a.status == http.StatusOK && json.Unmarshal(a.body, into) == nil, nil
}

type protected struct {
	Resource string   `json:"resource"`
	Servers  []string `json:"authorization_servers"`
	Scopes   []string `json:"scopes_supported"`
}

type server struct {
	Issuer     string   `json:"issuer"`
	Authorize  string   `json:"authorization_endpoint"`
	Token      string   `json:"token_endpoint"`
	Register   string   `json:"registration_endpoint"`
	Challenges []string `json:"code_challenge_methods_supported"`
	Methods    []string `json:"token_endpoint_auth_methods_supported"`
	Scopes     []string `json:"scopes_supported"`
	SaysWho    bool     `json:"authorization_response_iss_parameter_supported"`
}

var (
	metadataParam = regexp.MustCompile(`(?i)\bresource_metadata="?([^",\s]+)`)
	scopeParam    = regexp.MustCompile(`(?i)\bscope="([^"]*)"`)
)

const hello = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"ahoy","version":"1"}}}`

// Find implements bottool.Doors.
func (c *Client) Find(ctx context.Context, address string) (bottool.Realm, error) {
	ctx, cancel := context.WithTimeout(ctx, callLimit)
	defer cancel()
	at, err := c.allowed(address)
	if err != nil {
		return bottool.Realm{}, bottool.ErrNoSignIn
	}
	first, err := c.call(ctx, http.MethodPost, address, map[string]string{"Content-Type": "application/json", "Accept": "application/json, text/event-stream"}, []byte(hello))
	if err != nil {
		return bottool.Realm{}, err
	}
	challenge := strings.Join(first.header.Values("WWW-Authenticate"), ", ")
	base, path := at.Scheme+"://"+at.Host, strings.TrimRight(at.EscapedPath(), "/")

	var places []string
	if m := metadataParam.FindStringSubmatch(challenge); m != nil {
		places = append(places, m[1])
	}
	places = append(places, base+"/.well-known/oauth-protected-resource"+path)
	if path != "" {
		places = append(places, base+"/.well-known/oauth-protected-resource")
	}
	var what protected
	for _, place := range places {
		var doc protected
		found, err := c.document(ctx, place, &doc)
		if err != nil {
			return bottool.Realm{}, err
		}
		if found && len(doc.Servers) > 0 {
			what = doc
			break
		}
	}
	switch {
	case len(what.Servers) > 0:
		// Its access is asked for that resource: it cannot name one of someone else.
		if r, err := url.Parse(what.Resource); err != nil || r.Scheme != at.Scheme || !strings.EqualFold(r.Host, at.Host) {
			return bottool.Realm{}, bottool.ErrNoSignIn
		}
	case first.status == http.StatusUnauthorized: // from before there was such a document
		what = protected{Resource: address, Servers: []string{base}}
	default:
		return bottool.Realm{}, bottool.ErrNoSignIn
	}

	s, err := c.serverOf(ctx, what.Servers[0])
	if err != nil {
		return bottool.Realm{}, err
	}
	r := bottool.Realm{
		Issuer: s.Issuer, Authorize: s.Authorize, Token: s.Token, Register: s.Register,
		Resource: what.Resource, Scopes: what.Scopes, Methods: s.Methods, SaysWho: s.SaysWho,
	}
	if m := scopeParam.FindStringSubmatch(challenge); m != nil {
		r.Scopes = strings.Fields(m[1])
	}
	// Without it some give an access that nothing renews.
	if slices.Contains(s.Scopes, "offline_access") && !slices.Contains(r.Scopes, "offline_access") {
		r.Scopes = append(slices.Clone(r.Scopes), "offline_access")
	}
	return r, nil
}

func (c *Client) serverOf(ctx context.Context, issuer string) (server, error) {
	at, err := c.allowed(issuer)
	if err != nil {
		return server{}, bottool.ErrNoSignIn
	}
	base, path := at.Scheme+"://"+at.Host, strings.TrimRight(at.EscapedPath(), "/")
	places := []string{base + "/.well-known/oauth-authorization-server" + path, base + "/.well-known/openid-configuration" + path}
	if path != "" {
		places = append(places, base+path+"/.well-known/openid-configuration")
	}
	for _, place := range places {
		var s server
		found, err := c.document(ctx, place, &s)
		if err != nil {
			return server{}, err
		}
		if !found || strings.TrimRight(s.Issuer, "/") != strings.TrimRight(issuer, "/") {
			continue
		}
		_, authorize := c.allowed(s.Authorize)
		_, token := c.allowed(s.Token)
		if authorize != nil || token != nil || !slices.Contains(s.Challenges, "S256") {
			return server{}, bottool.ErrNoSignIn
		}
		if _, err := c.allowed(s.Register); err != nil {
			s.Register = ""
		}
		return s, nil
	}
	return server{}, bottool.ErrNoSignIn
}

// Introduce implements bottool.Doors.
func (c *Client) Introduce(ctx context.Context, r bottool.Realm, redirect string) (bottool.App, error) {
	ctx, cancel := context.WithTimeout(ctx, callLimit)
	defer cancel()
	method := bottool.MethodNone
	if len(r.Methods) > 0 && !slices.Contains(r.Methods, method) {
		method = bottool.MethodBasic
		if slices.Contains(r.Methods, bottool.MethodPost) {
			method = bottool.MethodPost
		}
	}
	in := map[string]any{
		"client_name": "Ahoy", "redirect_uris": []string{redirect}, "grant_types": []string{"authorization_code", "refresh_token"},
		"response_types": []string{"code"}, "token_endpoint_auth_method": method,
	}
	if len(r.Scopes) > 0 {
		in["scope"] = strings.Join(r.Scopes, " ")
	}
	body, err := json.Marshal(in)
	if err != nil {
		return bottool.App{}, err
	}
	a, err := c.call(ctx, http.MethodPost, r.Register, map[string]string{"Content-Type": "application/json"}, body)
	if err != nil {
		return bottool.App{}, err
	}
	var out struct {
		ID     string `json:"client_id"`
		Secret string `json:"client_secret"`
		Method string `json:"token_endpoint_auth_method"`
	}
	if a.status/100 != 2 || json.Unmarshal(a.body, &out) != nil {
		return bottool.App{}, fmt.Errorf("it did not register Ahoy: %d", a.status)
	}
	app := bottool.App{ID: out.ID, Secret: out.Secret, Method: method}
	if out.Method != "" {
		app.Method = out.Method
	}
	if app.Method == bottool.MethodNone {
		app.Secret = "" // some give one that is not to be shown
	}
	return app, app.Validate()
}

// Enter implements bottool.Doors.
func (c *Client) Enter(ctx context.Context, a bottool.Attempt, code, redirect string) (bottool.Grant, error) {
	g := bottool.Grant{Token: a.Token, Resource: a.Resource, App: a.App}
	return c.token(ctx, g, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirect}, "code_verifier": {a.Verifier}})
}

// Renew implements bottool.Doors.
func (c *Client) Renew(ctx context.Context, g bottool.Grant) (bottool.Grant, error) {
	return c.token(ctx, g, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {g.Refresh}})
}

func (c *Client) token(ctx context.Context, g bottool.Grant, form url.Values) (bottool.Grant, error) {
	header := map[string]string{"Content-Type": "application/x-www-form-urlencoded"}
	form.Set("resource", g.Resource)
	if g.App.Method == bottool.MethodBasic && g.App.Secret != "" {
		req := http.Request{Header: http.Header{}}
		req.SetBasicAuth(url.QueryEscape(g.App.ID), url.QueryEscape(g.App.Secret))
		header["Authorization"] = req.Header.Get("Authorization")
	} else {
		form.Set("client_id", g.App.ID)
		if g.App.Secret != "" {
			form.Set("client_secret", g.App.Secret)
		}
	}
	a, err := c.call(ctx, http.MethodPost, g.Token, header, []byte(form.Encode()))
	if err != nil {
		return g, err
	}
	var out struct {
		Access  string      `json:"access_token"`
		Refresh string      `json:"refresh_token"`
		Type    string      `json:"token_type"`
		Lasts   json.Number `json:"expires_in"`
		Error   string      `json:"error"`
	}
	bad := json.Unmarshal(a.body, &out)
	// Some refuse with a 200.
	switch out.Error {
	case "":
	case "invalid_grant", "invalid_client", "unauthorized_client", "bad_refresh_token", "bad_verification_code", "incorrect_client_credentials":
		return g, bottool.ErrOver
	default:
		return g, fmt.Errorf("it refused with %.60q", out.Error)
	}
	if a.status/100 != 2 || bad != nil {
		return g, fmt.Errorf("it answered %d", a.status)
	}
	if out.Access == "" || len(out.Access)+len(out.Refresh) > maxToken || strings.ContainsFunc(out.Access, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return g, errors.New("its access is not valid")
	}
	if out.Type != "" && !strings.EqualFold(out.Type, "bearer") {
		return g, errors.New("its access is of another kind")
	}
	g.Access = out.Access
	if out.Refresh != "" {
		g.Refresh = out.Refresh
	}
	lasts, _ := out.Lasts.Float64()
	return g.Lasting(c.now(), time.Duration(min(max(lasts, 0), 10*365*86400))*time.Second), nil
}
