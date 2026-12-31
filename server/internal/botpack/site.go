package botpack

import (
	"encoding/hex"
	"net/url"
	"strconv"
	"strings"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/google/uuid"
)

// Site is where the pages of the bots are on the web. Each page of each
// environment has a name of its own there, so what one keeps in a browser is
// out of reach for the others.
type Site struct {
	scheme string
	host   string // what follows the name, with its dot and its port
}

// NewSite reads an address with a * for each page, as https://*.bots.example.com.
// An empty one is a site without pages.
func NewSite(address string) (Site, error) {
	if address == "" {
		return Site{}, nil
	}
	u, err := url.Parse(address)
	if err != nil {
		return Site{}, err
	}
	return Site{scheme: u.Scheme, host: strings.ToLower(strings.TrimPrefix(u.Host, "*"))}, nil
}

// Has reports whether bots have pages here.
func (s Site) Has() bool { return s.host != "" }

// Secure reports whether it is served over https.
func (s Site) Secure() bool { return s.scheme == "https" }

// Scheme is http or https.
func (s Site) Scheme() string { return s.scheme }

// Holds reports whether a host is of this site, of a page or not.
func (s Site) Holds(host string) bool {
	return s.Has() && strings.HasSuffix(strings.ToLower(host), s.host)
}

// HostOf is the host of a name without a port, as those of certificates.
func (s Site) HostOf(name string) string {
	if at := strings.LastIndexByte(s.host, ':'); at >= 0 {
		return name + s.host[at:]
	}
	return name
}

// PlacePage names a page of an environment of a bot.
type PlacePage struct {
	Program identity.ProgramID
	Page    string
	Place   int // from 1
}

// Address is where a page is, without the slash at its end.
func (s Site) Address(p PlacePage) string {
	return s.scheme + "://" + p.Page + "-" + strconv.Itoa(p.Place) + "-" + strings.ReplaceAll(p.Program.String(), "-", "") + s.host
}

// Read returns the page that a host names. It says false for a host that names
// none; the page may still not be there.
func (s Site) Read(host string) (PlacePage, bool) {
	name, ok := strings.CutSuffix(strings.ToLower(host), s.host)
	if !ok || !s.Has() {
		return PlacePage{}, false
	}
	parts := strings.Split(name, "-")
	if len(parts) < 3 {
		return PlacePage{}, false
	}
	last := len(parts) - 1
	raw, err := hex.DecodeString(parts[last])
	if err != nil || len(raw) != len(uuid.UUID{}) {
		return PlacePage{}, false
	}
	id, err := identity.ParseProgramID(uuid.UUID(raw).String())
	place, wrong := strconv.Atoi(parts[last-1])
	if err != nil || wrong != nil || place < 1 || strconv.Itoa(place) != parts[last-1] {
		return PlacePage{}, false
	}
	return PlacePage{Program: id, Page: strings.Join(parts[:last-1], "-"), Place: place}, true
}

// Page returns one of the package by its id.
func (m Manifest) Page(id string) (Page, bool) {
	for _, p := range m.Pages {
		if p.ID == id {
			return p, true
		}
	}
	return Page{}, false
}

// Serves reports whether a page is on: a public one is once the person in charge
// turns it on, and the others always are. Who manages a channel decides whether
// one for its people is seen there.
func (s Setup) Serves(p Page) bool { return p.Access != AccessPublic || s.Published[p.ID] }
