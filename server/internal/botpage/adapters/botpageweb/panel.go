package botpageweb

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf16"

	"github.com/ahoy-network/ahoy/server/internal/botpage"
	"github.com/ahoy-network/ahoy/server/internal/errx"
)

const (
	// tokenHeader is where a panel shows the token that Ahoy gave it.
	tokenHeader = "Ahoy-Panel"
	// viewerHeader is where its connector reads who looks at it.
	viewerHeader = "Ahoy-Viewer"
)

type viewerKey struct{}

//go:embed panel.js
var panelScript string

// panel serves a page that is beside the conversation of a channel. Browsers
// keep no cookie for a page inside of another site's, so who looks comes in a
// header, and only in what the panel asks by itself. What the browser loads, as
// the page and its images, comes without it, and the connector is told nobody.
func (h *Handler) panel(ctx context.Context, cancel context.CancelFunc, w http.ResponseWriter, r *http.Request, page botpage.Page) {
	if r.URL.Path == botpage.PanelScript {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		home, _ := json.Marshal(h.home)
		_, _ = strings.NewReplacer(`"{home}"`, string(home)).WriteString(w, panelScript)
		return
	}
	ctx = context.WithValue(ctx, pageKey{}, page)
	token := r.Header.Get(tokenHeader)
	if token == "" {
		if (r.Method != http.MethodGet && r.Method != http.MethodHead) || r.Header.Get("Upgrade") != "" {
			h.unknown(w)
			return
		}
		go h.watch(ctx, cancel, h.visiting(r.Host, ""))
		h.proxy.ServeHTTP(w, r.WithContext(ctx))
		return
	}
	v, err := h.queries.Viewer(ctx, page, token)
	var e *errx.Error
	if errx.As(err, &e) && e.HTTPStatus == http.StatusForbidden {
		h.unknown(w)
		return
	}
	if err != nil {
		h.refuse(w, r, err)
		return
	}
	who, err := json.Marshal(botpage.CardOf(v))
	if err != nil {
		h.refuse(w, r, errx.Wrap(err, "write who looks", errx.TypeInternal))
		return
	}
	// What stays open ends with its token, and the panel asks again.
	go h.watch(ctx, cancel, func(ctx context.Context) error {
		if _, err := h.queries.Find(ctx, r.Host); err != nil {
			return err
		}
		_, err := h.queries.Viewer(ctx, page, token)
		return err
	})
	h.proxy.ServeHTTP(w, r.WithContext(context.WithValue(ctx, viewerKey{}, ascii(string(who)))))
}

// unsay takes out what only Ahoy may write. Many servers read a name with _ as
// the same one with -.
func unsay(head http.Header) {
	for name := range head {
		if plain := strings.ReplaceAll(name, "_", "-"); strings.EqualFold(plain, tokenHeader) || strings.EqualFold(plain, viewerHeader) {
			delete(head, name)
		}
	}
}

// unknown refuses what does not say who looks. The header tells it apart from an
// answer of the connector.
func (h *Handler) unknown(w http.ResponseWriter) {
	w.Header().Set(tokenHeader, "refused")
	w.Header().Set("Cache-Control", "no-store")
	http.Error(w, "Ahoy does not know who asks", http.StatusUnauthorized)
}

// ascii writes a JSON with nothing that a header may not carry.
func ascii(text string) string {
	var out strings.Builder
	for _, r := range text {
		if r < 0x7f {
			out.WriteRune(r)
			continue
		}
		for _, unit := range utf16.Encode([]rune{r}) {
			fmt.Fprintf(&out, `\u%04x`, unit)
		}
	}
	return out.String()
}
