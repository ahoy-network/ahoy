package bottool

import (
	"encoding/json"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/setting"
)

// Limits of a description.
const (
	MaxDescription = 64 << 10 // of the file
	maxNameLen     = 200
	maxAboutLen    = 500
	maxAddressLen  = 1000
	maxHeaders     = 20
)

// described is a server.json, the file with which the public registry of MCP
// describes a server. What Ahoy does not use is not here.
type described struct {
	Name        string            `json:"name"`
	Title       string            `json:"title"`
	Description string            `json:"description"`
	Remotes     []remote          `json:"remotes"`
	Packages    []json.RawMessage `json:"packages"`
}

type remote struct {
	Type    string   `json:"type"`
	URL     string   `json:"url"`
	Headers []header `json:"headers"`
}

type header struct {
	Name string `json:"name"`
	input
	Variables map[string]input `json:"variables"`
}

type input struct {
	Description string   `json:"description"`
	Value       string   `json:"value"`
	Default     string   `json:"default"`
	Format      string   `json:"format"`
	Choices     []string `json:"choices"`
	Required    bool     `json:"isRequired"`
	Secret      bool     `json:"isSecret"`
}

var (
	namePattern   = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.-]*/[a-zA-Z0-9][a-zA-Z0-9._-]*$`)
	headerPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9-]{0,99}$`)
	holePattern   = regexp.MustCompile(`\{([^{}]*)\}`)
	// ours are the headers of the protocol, and those that say where a request
	// goes and where it ends.
	ours = []string{"accept", "connection", "content-length", "content-type", "host", "last-event-id", "mcp-protocol-version", "mcp-session-id", "te", "trailer", "transfer-encoding", "upgrade"}
)

// Read reads a server.json. What it refuses, it says to whoever wrote it.
func Read(raw string) (Offer, error) {
	wrong := func(why string) (Offer, error) { return Offer{}, errx.Validation(why) }
	if len(raw) > MaxDescription {
		return wrong("the file is too long for a description")
	}
	// The registry answers with the description inside of something else.
	var found struct {
		described
		Server *described `json:"server"`
	}
	if err := json.Unmarshal([]byte(raw), &found); err != nil {
		return wrong("this is not valid JSON; check that nothing is missing at the end")
	}
	d := found.described
	if found.Server != nil {
		d = *found.Server
	}
	o := Offer{Name: strings.TrimSpace(d.Name), Title: strings.TrimSpace(d.Title), About: strings.TrimSpace(d.Description), Headers: []Header{}, Asks: []setting.Spec{}}
	if len(o.Name) > maxNameLen || !namePattern.MatchString(o.Name) {
		return wrong(`"name" must be like com.example/warehouse`)
	}
	if o.Title == "" {
		_, o.Title, _ = strings.Cut(o.Name, "/")
	}
	if !line(o.Title, setting.MaxNameLen) {
		return wrong(`"title" must be one short line`)
	}
	if !line(o.About, maxAboutLen) {
		return wrong(`"description" is missing or too long; people read it to choose`)
	}
	reachable := func(r remote) bool { return r.Type == "streamable-http" }
	// Some have an address to sign in with a browser and another for a key.
	i := slices.IndexFunc(d.Remotes, func(r remote) bool { return reachable(r) && len(r.Headers) > 0 })
	if i < 0 {
		i = slices.IndexFunc(d.Remotes, reachable)
	}
	if i < 0 {
		if len(d.Packages) > 0 {
			return wrong("this one is a program to install, and a bot only takes one with a web address; a program goes in the zip of the bot")
		}
		return wrong(`it has no web address: "remotes" needs one of type "streamable-http"`)
	}
	at := d.Remotes[i]
	if err := address(at.URL); err != nil {
		return Offer{}, err
	}
	o.Address = at.URL
	if len(at.Headers) > maxHeaders {
		return wrong("it asks for too many headers")
	}
	for _, h := range at.Headers {
		if err := o.read(h); err != nil {
			return Offer{}, err
		}
	}
	specs := make([]*setting.Spec, len(o.Asks))
	for i := range o.Asks {
		specs[i] = &o.Asks[i]
	}
	if err := setting.Read(specs); err != nil {
		return wrong("what it asks for is not right: " + err.Error())
	}
	return o, nil
}

func line(text string, most int) bool {
	return text != "" && utf8.RuneCountInString(text) <= most && !strings.ContainsFunc(text, unicode.IsControl)
}

// address says why a bot cannot use that one. Without encryption the access would
// be read on its way, except inside of the bot's own machine.
func address(raw string) error {
	if strings.ContainsAny(raw, "{}") {
		return errx.Validation("its address has a part to fill in, which Ahoy cannot do yet; write the whole address")
	}
	at, err := url.Parse(raw)
	if err != nil || at.Host == "" || at.User != nil || len(raw) > maxAddressLen {
		return errx.Validation("its address is not valid")
	}
	if at.Scheme == "https" {
		return nil
	}
	ip, err := netip.ParseAddr(at.Hostname())
	if at.Scheme == "http" && (at.Hostname() == "localhost" || (err == nil && ip.IsLoopback())) {
		return nil
	}
	return errx.Validation("its address must start with https://")
}

// read adds a header and what it asks for.
func (o *Offer) read(h header) error {
	name := strings.TrimSpace(h.Name)
	if !headerPattern.MatchString(name) || slices.Contains(ours, strings.ToLower(name)) {
		return errx.Validation("it cannot have a header called " + printable(name))
	}
	if slices.ContainsFunc(o.Headers, func(x Header) bool { return strings.EqualFold(x.Name, name) }) {
		return errx.Validation("it has the header " + name + " twice")
	}
	if strings.ContainsFunc(h.Value, unicode.IsControl) || len(h.Value) > setting.MaxLineLen {
		return errx.Validation("the value of the header " + name + " is not valid")
	}
	if h.Value == "" {
		label := name
		if strings.EqualFold(name, "Authorization") {
			label = "Key"
		}
		o.Headers = append(o.Headers, Header{Name: name, Value: "{" + o.ask(name, label, h.input) + "}"})
		return nil
	}
	holes := holePattern.FindAllStringSubmatch(h.Value, -1)
	if len(holes) == 0 && h.Secret {
		return errx.Validation("the header " + name + " has a secret written in it; leave its value out, and each bot is asked for its own")
	}
	ids := map[string]string{} // by the name it has in the file
	for _, hole := range holes {
		if ids[hole[1]] != "" {
			continue
		}
		in, said := h.Variables[hole[1]]
		if !said {
			in = h.input
			in.Default, in.Choices = "", nil
		}
		in.Secret, in.Required = in.Secret || h.Secret, in.Required || h.Required
		ids[hole[1]] = o.ask(hole[1], label(hole[1]), in)
	}
	value := holePattern.ReplaceAllStringFunc(h.Value, func(hole string) string { return "{" + ids[strings.Trim(hole, "{}")] + "}" })
	o.Headers = append(o.Headers, Header{Name: name, Value: value})
	return nil
}

// ask adds something to ask for, and returns its id.
func (o *Offer) ask(name, label string, in input) string {
	base := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-':
			return r
		}
		return '_'
	}, strings.ToLower(name))
	if base == "" || base[0] < 'a' || base[0] > 'z' {
		base = "v" + base
	}
	base = base[:min(len(base), 35)]
	id := base
	for n := 2; slices.ContainsFunc(o.Asks, func(s setting.Spec) bool { return s.ID == id }); n++ {
		id = base + "_" + strconv.Itoa(n)
	}
	s := setting.Spec{ID: id, Name: label, Hint: hint(in.Description), Type: setting.Text, Required: in.Required, Default: setting.Scalar(in.Default)}
	switch {
	case in.Secret:
		s.Type, s.Default = setting.Secret, ""
	case len(in.Choices) > 0:
		s.Type = setting.Select
		for _, c := range in.Choices {
			s.Options = append(s.Options, setting.Option{Value: c, Name: c})
		}
	case in.Format == "number":
		s.Type = setting.Number
	case in.Format == "boolean":
		s.Type = setting.Boolean
	}
	o.Asks = append(o.Asks, s)
	return id
}

// hint is a description as a form shows it.
func hint(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	if r := []rune(text); len(r) > setting.MaxHintLen {
		return strings.TrimSpace(string(r[:setting.MaxHintLen-1])) + "…"
	}
	return text
}

// label is the name of a variable as people read it: api_key is API key.
func label(name string) string {
	words := strings.FieldsFunc(name, func(r rune) bool { return r == '_' || r == '-' || r == ' ' })
	for i, w := range words {
		switch w = strings.ToLower(w); w {
		case "api", "id", "url":
			words[i] = strings.ToUpper(w)
		default:
			if i == 0 {
				first, size := utf8.DecodeRuneInString(w)
				w = string(unicode.ToUpper(first)) + w[size:]
			}
			words[i] = w
		}
	}
	if len(words) == 0 {
		return "Key"
	}
	return strings.Join(words, " ")
}

// printable is a name that someone else wrote, for an error.
func printable(name string) string {
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, name)
	if r := []rune(name); len(r) > 60 {
		name = string(r[:60]) + "…"
	}
	return `"` + name + `"`
}
