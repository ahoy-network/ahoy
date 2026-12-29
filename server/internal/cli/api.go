package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
)

// maxAnswer is the longest answer read from a server.
const maxAnswer = 1 << 20

// What the server answers.
type (
	device struct {
		DeviceCode              string `json:"device_code"`
		UserCode                string `json:"user_code"`
		VerificationURI         string `json:"verification_uri"`
		VerificationURIComplete string `json:"verification_uri_complete"`
		ExpiresIn               int    `json:"expires_in"`
		Interval                int    `json:"interval"`
	}
	tokenRequest struct {
		DeviceCode string `json:"device_code"`
		Name       string `json:"name"`
	}
	user struct {
		Handle string `json:"handle"`
		Name   string `json:"name"`
		Email  string `json:"email"`
	}
	issued struct {
		Machine struct {
			Name string `json:"name"`
		} `json:"machine"`
		User   user   `json:"user"`
		Secret string `json:"secret"`
	}
	whoami struct {
		Machine string     `json:"machine"`
		User    user       `json:"user"`
		Servers []serverIn `json:"servers"`
		Limited bool       `json:"limited"`
	}
	// serverIn is a server the person is in, and what they are called there.
	serverIn struct {
		Slug   string `json:"slug"`
		Name   string `json:"name"`
		Handle string `json:"handle"`
	}
)

func (u user) label() string {
	name := u.Name
	if name == "" {
		name = u.Handle
	}
	switch {
	case name == "":
		return u.Email
	case u.Email == "":
		return name
	default:
		return name + " (" + u.Email + ")"
	}
}

// apiError is a refusal of the server.
type apiError struct {
	Status  int
	Code    string
	Message string
}

func (e *apiError) Error() string { return e.Message }

func isStatus(err error, status int) bool {
	var e *apiError
	return errors.As(err, &e) && e.Status == status
}

// serverURL returns the address of a server as it is kept. The credential
// travels in every request, so a plain connection may not leave the machine.
func serverURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(raw), "/"))
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("%q is not the address of a server; it looks like https://ahoy.example.com", raw)
	}
	switch {
	case u.Scheme == "https", u.Scheme == "http" && loopback(u.Hostname()):
		return u.String(), nil
	case u.Scheme == "http":
		return "", fmt.Errorf("%s is not encrypted: others could read or change what goes through it; use https", raw)
	default:
		return "", fmt.Errorf("%q is not the address of a server; it looks like https://ahoy.example.com", raw)
	}
}

func loopback(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && ip.IsLoopback()
}

// api calls one server.
type api struct {
	http   *http.Client
	base   string
	secret string
	chat   string // the chat it speaks for, if any
	// session is the one of the protocol. The server knows by it what connects
	// with a workspace key, which names no chat.
	session string
}

func (c *CLI) api(base, secret string) *api {
	// A redirect would turn a POST into a GET, and the address to keep is the
	// one that answers.
	hc := *c.HTTP
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &api{http: &hc, base: base, secret: secret}
}

// call sends in, if any, as JSON and reads the answer into out, if any.
func (a *api) call(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	kind := ""
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body, kind = bytes.NewReader(raw), "application/json"
	}
	_, raw, err := a.send(ctx, method, path, kind, body)
	if err != nil || out == nil {
		return err
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return notAhoy(a.base, http.StatusOK)
	}
	return nil
}

// send makes one request and returns what the server answers.
func (a *api) send(ctx context.Context, method, path, kind string, body io.Reader) (http.Header, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, a.base+path, body)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "ahoy/"+Version)
	if kind != "" {
		req.Header.Set("Content-Type", kind)
	}
	if a.secret != "" {
		req.Header.Set("Authorization", "Bearer "+a.secret)
	}
	if a.chat != "" {
		req.Header.Set("Ahoy-Session", a.chat)
	}
	if a.session != "" {
		req.Header.Set("Mcp-Session-Id", a.session)
	}
	res, err := a.http.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("%s cannot be reached: %w", a.base, err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxAnswer))
	if err != nil {
		return nil, nil, fmt.Errorf("%s stopped answering: %w", a.base, err)
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return nil, nil, refusal(a.base, res, raw)
	}
	return res.Header, raw, nil
}

func notAhoy(base string, status int) error {
	return &apiError{Status: status, Message: base + " does not answer like an Ahoy server; check the address"}
}

func refusal(base string, res *http.Response, raw []byte) error {
	if to := res.Header.Get("Location"); to != "" && res.StatusCode < 400 {
		return &apiError{Status: res.StatusCode, Message: base + " redirects to " + to + "; use the address that answers"}
	}
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &body); err != nil || body.Error.Message == "" {
		if res.StatusCode >= http.StatusInternalServerError {
			return &apiError{Status: res.StatusCode, Message: fmt.Sprintf("%s is not available right now (%d)", base, res.StatusCode)}
		}
		return notAhoy(base, res.StatusCode)
	}
	return &apiError{Status: res.StatusCode, Code: body.Error.Code, Message: body.Error.Message}
}
