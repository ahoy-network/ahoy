// Package botpageweb serves the pages of bots, each at its own address. What is
// there is code of others: it is served apart from Ahoy, in another domain, and
// it never gets a credential of whoever visits it.
package botpageweb

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"slices"
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/botpack"
	"github.com/ahoy-network/ahoy/server/internal/botpage"
	"github.com/ahoy-network/ahoy/server/internal/botrun"
	"github.com/ahoy-network/ahoy/server/internal/errx"
)

const (
	// stillEvery is how often who holds a connection is checked again.
	stillEvery = 15 * time.Second
	// maxPass is the most that is read of a form with a pass.
	maxPass = 8 << 10
	// atOnce is how many connections an environment gets. Each is a program in
	// its machine, and a public page is open to the internet.
	atOnce = 64
)

// Handler serves every page.
type Handler struct {
	commands botpage.Commands
	queries  botpage.Queries
	site     botpack.Site
	home     string // the address of Ahoy
	log      *slog.Logger
	proxy    *httputil.ReverseProxy
	every    time.Duration
}

type pageKey struct{}

func pageOf(ctx context.Context) botpage.Page {
	p, _ := ctx.Value(pageKey{}).(botpage.Page)
	return p
}

// New builds the handler.
func New(commands botpage.Commands, queries botpage.Queries, line botrun.Line, site botpack.Site, home string, log *slog.Logger) *Handler {
	h := &Handler{commands: commands, queries: queries, site: site, home: home, log: log, every: stillEvery}
	h.proxy = &httputil.ReverseProxy{
		FlushInterval: -1,
		Rewrite: func(r *httputil.ProxyRequest) {
			p := pageOf(r.In.Context())
			// The name only tells apart the connections that may be used again.
			r.Out.URL.Scheme, r.Out.URL.Host = "http", fmt.Sprintf("%s-%d-%d", p.Program, p.Place, p.Port)
			r.Out.Header["X-Forwarded-For"] = r.In.Header["X-Forwarded-For"]
			r.SetXForwarded()
			r.Out.Host = r.In.Host
			r.Out.Header.Set("X-Forwarded-Proto", site.Scheme())
			without(r.Out, h.cookie())
			// Only Ahoy says who looks: what the browser wrote there goes out.
			unsay(r.Out.Header)
			if v, _ := r.In.Context().Value(viewerKey{}).(string); v != "" {
				r.Out.Header.Set(viewerHeader, v)
			}
		},
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				p := pageOf(ctx)
				return line.Dial(ctx, p.Tenant, p.Program, p.Place, p.Port)
			},
			DisableCompression: true, MaxConnsPerHost: atOnce, MaxIdleConnsPerHost: 8, IdleConnTimeout: 30 * time.Second,
		},
		// What only one person may see is not kept by what is in between, and
		// their browser asks again, so that it is known who asks.
		ModifyResponse: func(r *http.Response) error {
			if p := pageOf(r.Request.Context()); p.Channel || p.Beside {
				// Added to what the page says, so it can only be stricter.
				r.Header.Add("Content-Security-Policy", "frame-ancestors "+home)
			}
			if !pageOf(r.Request.Context()).Public && !strings.Contains(strings.ToLower(r.Header.Get("Cache-Control")), "no-store") {
				r.Header.Set("Cache-Control", "private, no-cache")
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if r.Context().Err() == nil {
				h.say(w, http.StatusBadGateway, "It does not answer", "It may be off or starting. Try again in a moment.")
			}
		},
		ErrorLog: slog.NewLogLogger(log.Handler(), slog.LevelDebug),
	}
	return h
}

// cookie is the name of the one with the visit. With its prefix, a browser
// takes it only from this very address.
func (h *Handler) cookie() string {
	if h.site.Secure() {
		return "__Host-ahoy_page"
	}
	return "ahoy_page"
}

// without takes a cookie out of a request.
func without(r *http.Request, name string) {
	all := r.Cookies()
	kept := slices.DeleteFunc(slices.Clone(all), func(c *http.Cookie) bool { return c.Name == name })
	if len(kept) == len(all) {
		return
	}
	r.Header.Del("Cookie")
	for _, c := range kept {
		r.AddCookie(c)
	}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	if r.URL.Path == botpage.CertificatePath && !h.site.Holds(r.Host) {
		h.certify(w, r)
		return
	}
	page, err := h.queries.Find(ctx, r.Host)
	if err != nil {
		h.refuse(w, r, err)
		return
	}
	if page.Public {
		go h.watch(ctx, cancel, h.visiting(r.Host, ""))
		h.proxy.ServeHTTP(w, r.WithContext(context.WithValue(ctx, pageKey{}, page)))
		return
	}
	if page.Channel {
		h.panel(ctx, cancel, w, r, page)
		return
	}
	if r.URL.Path == botpage.EnterPath {
		h.enter(w, r, page)
		return
	}
	if !h.own(r, page) {
		h.refuse(w, r, botpage.ErrClosed())
		return
	}
	visit := ""
	if c, err := r.Cookie(h.cookie()); err == nil {
		visit = c.Value
	}
	if err := h.queries.Check(ctx, page, visit); err != nil {
		if visit == "" && framed(r, page) {
			h.say(w, http.StatusForbidden, "It cannot be shown here now", "Load it again, with the button above. If it says this again, your browser does not let it open inside of Ahoy: open it in another tab, with the button next to it.")
			return
		}
		h.refuse(w, r, err)
		return
	}
	go h.watch(ctx, cancel, h.visiting(r.Host, visit))
	h.proxy.ServeHTTP(w, r.WithContext(context.WithValue(ctx, pageKey{}, page)))
}

// certify tells the proxy whether to ask for a certificate for a name. Without
// this, anyone could make it ask for as many as they like.
func (h *Handler) certify(w http.ResponseWriter, r *http.Request) {
	if _, err := h.queries.Find(r.Context(), h.site.HostOf(r.URL.Query().Get("domain"))); err != nil {
		h.refuse(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// framed reports whether a request opens a page beside the conversation.
func framed(r *http.Request, page botpage.Page) bool {
	return page.Beside && r.Header.Get("Sec-Fetch-Dest") == "iframe"
}

// own reports whether a request comes from the page itself, or opens it in a
// tab. The pages of other bots are of the same site, so the browser would send
// the cookie with what they ask here, and also from a frame inside of theirs.
func (h *Handler) own(r *http.Request, page botpage.Page) bool {
	if from := r.Header.Get("Origin"); from != "" {
		return from == h.site.Address(page.PlacePage)
	}
	switch r.Header.Get("Sec-Fetch-Site") {
	case "", "none", "same-origin":
		return true
	}
	return r.Method == http.MethodGet && r.Header.Get("Sec-Fetch-Mode") == "navigate" && r.Header.Get("Sec-Fetch-Dest") == "document"
}

// visiting asks whether a visit to a page goes on.
func (h *Handler) visiting(host, visit string) func(context.Context) error {
	return func(ctx context.Context) error {
		page, err := h.queries.Find(ctx, host)
		if err != nil {
			return err
		}
		return h.queries.Check(ctx, page, visit)
	}
}

// watch ends what lasts, as a WebSocket, once who opened it may not.
func (h *Handler) watch(ctx context.Context, end context.CancelFunc, still func(context.Context) error) {
	look := time.NewTicker(h.every)
	defer look.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-look.C:
		}
		if still(ctx) != nil {
			end()
			return
		}
	}
}

// enter changes the pass that Ahoy gave for a cookie of this page.
func (h *Handler) enter(w http.ResponseWriter, r *http.Request, page botpage.Page) {
	if r.Method != http.MethodPost {
		h.refuse(w, r, botpage.ErrClosed())
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxPass)
	visit, err := h.commands.Enter(r.Context(), page, r.PostFormValue("pass"))
	if err != nil {
		h.refuse(w, r, err)
		return
	}
	c := &http.Cookie{
		Name: h.cookie(), Value: visit, Path: "/", MaxAge: int(botpage.VisitLasts.Seconds()),
		HttpOnly: true, Secure: h.site.Secure(), SameSite: http.SameSiteLaxMode,
	}
	if framed(r, page) && c.Secure {
		// Inside of Ahoy it is a cookie of another site. Partitioned, it is only
		// kept and sent there. Safari takes one since 26.2.
		c.SameSite, c.Partitioned = http.SameSiteNoneMode, true
	}
	http.SetCookie(w, c)
	w.Header().Set("Cache-Control", "no-store")
	if framed(r, page) {
		// Not a redirect: that one still comes from Ahoy, and own cannot tell it
		// from a frame that another bot makes. This one comes from the page.
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors "+h.home)
		_, _ = io.WriteString(w, `<!doctype html><title>Opening</title><meta http-equiv="refresh" content="0;url=`+html.EscapeString(page.Path)+`">`)
		return
	}
	w.Header().Set("Location", page.Path)
	w.WriteHeader(http.StatusSeeOther)
}

func (h *Handler) refuse(w http.ResponseWriter, r *http.Request, err error) {
	var e *errx.Error
	switch {
	case r.Context().Err() != nil || errors.Is(err, context.Canceled):
	case errx.As(err, &e) && e.HTTPStatus == http.StatusNotFound:
		h.say(w, http.StatusNotFound, "There is nothing here", "The page may be off, or the bot may have fewer environments now.")
	case errx.As(err, &e) && e.HTTPStatus == http.StatusForbidden:
		h.say(w, http.StatusForbidden, "Open this page from Ahoy", "Only who is in charge of the bot gets in, from the settings of the bot.")
	default:
		h.log.Error("a page of a bot was not served", "err", err)
		h.say(w, http.StatusInternalServerError, "Something went wrong", "Try again in a moment.")
	}
}

func (h *Handler) say(w http.ResponseWriter, status int, title, text string) {
	head := w.Header()
	head.Set("Content-Type", "text/html; charset=utf-8")
	head.Set("Cache-Control", "no-store")
	head.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors "+h.home)
	w.WriteHeader(status)
	_, _ = io.WriteString(w, strings.NewReplacer("{title}", html.EscapeString(title), "{text}", html.EscapeString(text), "{home}", html.EscapeString(h.home)).Replace(
		`<!doctype html><html lang="en"><meta name="viewport" content="width=device-width"><title>{title}</title>`+
			`<style>body{font:16px system-ui;display:grid;place-content:center;min-height:100vh;margin:0;padding:24px;box-sizing:border-box;text-align:center}h1{font-size:20px}</style>`+
			`<h1>{title}</h1><p>{text}</p><p><a href="{home}" target="_blank" rel="noopener">Go to Ahoy</a></p></html>`))
}
