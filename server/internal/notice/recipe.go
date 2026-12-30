package notice

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/plainyaml"
	"go.yaml.in/yaml/v3"
)

// Limits of a recipe.
const (
	MaxRecipeBytes = 64 << 10
	MaxEvents      = 50
	MaxGuideLen    = 2000
	MaxSignKeyLen  = 500
	// A value inside of a line is cut at one length, and one that has a line for
	// itself at another: a description may be as long as a book.
	maxInline = 300
	maxBlock  = 1500
)

const recipeVersion = 1

// Recipe says how to read what a service posts to its address: which of it is
// an event, and what is said of each in the channel. It is not code: it chooses
// and places values, and calls nobody.
type Recipe struct {
	Version   int           `yaml:"version"`
	Name      string        `yaml:"name"`
	About     string        `yaml:"about"`
	Setup     string        `yaml:"setup"` // what to do in the service
	Signature *Signature    `yaml:"signature"`
	Form      string        `yaml:"form"` // the field with the JSON, when it comes as a form
	ID        string        `yaml:"id"`   // what tells a delivery from others
	Events    []RecipeEvent `yaml:"events"`
}

// Signature is how the service proves that it was it: the HMAC-SHA256 of the
// body, with a key that both know.
type Signature struct {
	Header   string `yaml:"header"`
	Prefix   string `yaml:"prefix"`   // what comes before it in the header
	Encoding string `yaml:"encoding"` // hex, unless it says base64
	Key      string `yaml:"key"`      // ours, unless the service gives it: theirs
}

// RecipeEvent is something that happens in the service.
type RecipeEvent struct {
	ID       string           `yaml:"id"`
	Name     string           `yaml:"name"`
	Optional bool             `yaml:"optional"` // not chosen at first
	When     map[string]OneOf `yaml:"when"`     // all of them, by where the value is
	Thread   string           `yaml:"thread"`
	Title    string           `yaml:"title"`
	Text     string           `yaml:"text"`
}

// OneOf is one value, or several of which any will do.
type OneOf []string

// UnmarshalYAML implements yaml.Unmarshaler.
func (o *OneOf) UnmarshalYAML(n *yaml.Node) error {
	items := []*yaml.Node{n}
	if n.Kind == yaml.SequenceNode {
		items = n.Content
	}
	for _, x := range items {
		if x.Kind != yaml.ScalarNode || x.Tag == "!!null" {
			return fmt.Errorf("line %d: in when, write a value or a list of them", x.Line)
		}
		*o = append(*o, x.Value)
	}
	return nil
}

var (
	eventID    = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,39}$`)
	headerName = regexp.MustCompile(`^[A-Za-z0-9-]{1,100}$`)
	where      = regexp.MustCompile(`^[A-Za-z0-9_-]+(\.[A-Za-z0-9_-]+)*$`)
	hole       = regexp.MustCompile(`\{([^{}\n]*)\}`)
)

func wrongRecipe(format string, args ...any) error {
	return errx.Validation("recipe: "+fmt.Sprintf(format, args...)).WithDetail("field", "recipe")
}

// ParseRecipe reads a recipe, and says what is wrong with it.
func ParseRecipe(raw string) (Recipe, error) {
	var r Recipe
	if len(raw) > MaxRecipeBytes {
		return r, wrongRecipe("it takes more than 64 KB")
	}
	if err := plainyaml.Decode([]byte(raw), &r); err != nil {
		return r, wrongRecipe("%s", err)
	}
	return r, r.Validate()
}

// Validate checks the recipe.
func (r Recipe) Validate() error {
	switch {
	case r.Version != recipeVersion:
		return wrongRecipe("version must be %d", recipeVersion)
	case !oneLine(r.Name, MaxNameLen):
		return wrongRecipe("name must have between 1 and %d characters, in one line", MaxNameLen)
	case r.About != "" && !oneLine(r.About, MaxWordLen):
		return wrongRecipe("about has at most %d characters, in one line", MaxWordLen)
	case len([]rune(r.Setup)) > MaxGuideLen:
		return wrongRecipe("setup has at most %d characters", MaxGuideLen)
	case len(r.Events) == 0 || len(r.Events) > MaxEvents:
		return wrongRecipe("it needs between 1 and %d events", MaxEvents)
	}
	if err := r.Signature.validate(); err != nil {
		return err
	}
	if err := holes("id", r.ID); err != nil {
		return err
	}
	ids := map[string]bool{}
	for i, e := range r.Events {
		at := fmt.Sprintf("event %d", i+1)
		if !eventID.MatchString(e.ID) {
			return wrongRecipe("%s: id must start with a letter and have up to 40 lowercase letters, digits, - or _", at)
		}
		at = "event " + e.ID
		switch {
		case ids[e.ID]:
			return wrongRecipe("%s: there are two with that id", at)
		case !oneLine(e.Name, MaxNameLen):
			return wrongRecipe("%s: name must have between 1 and %d characters, in one line", at, MaxNameLen)
		case strings.TrimSpace(e.Text) == "":
			return wrongRecipe("%s: text is what is said in the channel, and it is missing", at)
		case strings.ContainsAny(strings.TrimSpace(e.Thread+e.Title), "\r\n"):
			return wrongRecipe("%s: thread and title go in one line", at)
		}
		ids[e.ID] = true
		for place, values := range e.When {
			if !where.MatchString(place) || len(values) == 0 {
				return wrongRecipe("%s: in when, write where the value is, as pull_request.merged, and what it has to be", at)
			}
		}
		for field, text := range map[string]string{"thread": e.Thread, "title": e.Title, "text": e.Text} {
			if err := holes(at+": "+field, text); err != nil {
				return err
			}
		}
	}
	return nil
}

// Ours reports that the key is made here and written in the service.
func (s Signature) Ours() bool { return s.Key != "theirs" }

func (s *Signature) validate() error {
	switch {
	case s == nil:
		return nil
	case !headerName.MatchString(s.Header):
		return wrongRecipe("signature: header is the name of the one that has it, as X-Hub-Signature-256")
	case s.Encoding != "" && s.Encoding != "hex" && s.Encoding != "base64":
		return wrongRecipe("signature: encoding is hex or base64")
	case s.Key != "" && s.Key != "ours" && s.Key != "theirs":
		return wrongRecipe("signature: key is ours, when Ahoy makes it, or theirs, when the service does")
	}
	return nil
}

func oneLine(text string, most int) bool {
	return strings.TrimSpace(text) != "" && len([]rune(text)) <= most && !strings.ContainsAny(text, "\r\n\x00")
}

// holes checks the values that a text asks for.
func holes(field, text string) error {
	for _, h := range hole.FindAllStringSubmatch(text, -1) {
		if !where.MatchString(h[1]) {
			return wrongRecipe("%s: {%s} is not where a value is; write it as {pull_request.title} or {headers.X-Event}", field, h[1])
		}
	}
	if rest := hole.ReplaceAllString(text, ""); strings.ContainsAny(rest, "{}") {
		return wrongRecipe("%s: there is a { or a } on its own; they only go around a value", field)
	}
	return nil
}

// Event returns one by its id.
func (r Recipe) Event(id string) (RecipeEvent, bool) {
	i := slices.IndexFunc(r.Events, func(e RecipeEvent) bool { return e.ID == id })
	if i < 0 {
		return RecipeEvent{}, false
	}
	return r.Events[i], true
}

// Usual returns the events that are chosen at first.
func (r Recipe) Usual() []string {
	out := []string{}
	for _, e := range r.Events {
		if !e.Optional {
			out = append(out, e.ID)
		}
	}
	return out
}

// choose checks the events that someone wants, in the order of the recipe.
func (r Recipe) choose(ids []string) ([]string, error) {
	out := []string{}
	for _, id := range ids {
		if _, there := r.Event(id); !there {
			return nil, errx.Validation("there is no event "+strconv.Quote(word(id))+" in this recipe").WithDetail("field", "events")
		}
	}
	for _, e := range r.Events {
		if slices.Contains(ids, e.ID) {
			out = append(out, e.ID)
		}
	}
	if len(out) == 0 {
		return nil, errx.Validation("choose at least one event").WithDetail("field", "events")
	}
	return out, nil
}

// SignKey is what one shares with the service when the key is made here.
func SignKey() (string, error) {
	raw := make([]byte, secretBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", errx.Wrap(err, "generate signing key", errx.TypeInternal)
	}
	return hex.EncodeToString(raw), nil
}

// Signed reports whether a delivery is of who has the key.
func (r Recipe) Signed(key string, in Send) bool {
	if r.Signature == nil {
		return true
	}
	sent, ok := strings.CutPrefix(in.header(r.Signature.Header), r.Signature.Prefix)
	if key == "" || !ok {
		return false
	}
	decode := hex.DecodeString
	if r.Signature.Encoding == "base64" {
		decode = base64.StdEncoding.DecodeString
	}
	got, err := decode(sent)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write(in.Body)
	return hmac.Equal(got, mac.Sum(nil))
}

// Told is what a recipe makes of a delivery.
type Told struct {
	Event RecipeEvent
	Said  Said
	Text  string
}

// Read returns what a delivery says, by the first of the chosen events that it
// is. It reports false when it is none of them.
func (r Recipe) Read(in Send, chosen []string) (Told, bool, error) {
	found, err := r.values(in)
	if err != nil {
		return Told{}, false, err
	}
	for _, e := range r.Events {
		if !slices.Contains(chosen, e.ID) || !e.is(found) {
			continue
		}
		t := Told{Event: e, Text: found.text(e.Text), Said: Said{
			ID: short(found.whole(r.ID)), Thread: short(found.whole(e.Thread)), Title: cut(found.line(e.Title), MaxWordLen),
		}}
		if t.Text == "" {
			return t, false, errx.Validation("event " + e.ID + ": nothing of its text is in what was sent")
		}
		return t, true, nil
	}
	return Told{}, false, nil
}

func (r Recipe) values(in Send) (values, error) {
	body := in.Body
	if r.Form != "" && strings.HasPrefix(strings.ToLower(in.header("Content-Type")), "application/x-www-form-urlencoded") {
		form, err := url.ParseQuery(string(body))
		if err != nil || !form.Has(r.Form) {
			return values{}, errx.Validation("the form has no field " + r.Form)
		}
		body = []byte(form.Get(r.Form))
	}
	out := values{headers: in.Headers}
	d := json.NewDecoder(bytes.NewReader(body))
	d.UseNumber()
	if err := d.Decode(&out.body); err != nil {
		return values{}, errx.Validation("what was sent is not JSON")
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return values{}, errx.Validation("what was sent is not JSON")
	}
	return out, nil
}

func (e RecipeEvent) is(found values) bool {
	for place, any := range e.When {
		if got, there := found.at(place); !there || !slices.Contains(any, got) {
			return false
		}
	}
	return true
}

// values are what came: the JSON, and the headers under that name.
type values struct {
	headers map[string]string
	body    any
}

// at returns a value as a text. A group, a list, a null and an empty text are
// like one that is not there.
func (v values) at(place string) (string, bool) {
	if name, ok := strings.CutPrefix(place, "headers."); ok {
		got := v.headers[strings.ToLower(name)]
		return got, got != ""
	}
	now := v.body
	for step := range strings.SplitSeq(place, ".") {
		switch in := now.(type) {
		case map[string]any:
			now = in[step]
		case []any:
			i, err := strconv.Atoi(step)
			if err != nil || i < 0 || i >= len(in) {
				return "", false
			}
			now = in[i]
		default:
			return "", false
		}
	}
	switch got := now.(type) {
	case string:
		got = strings.ReplaceAll(got, "\x00", "")
		return got, strings.TrimSpace(got) != ""
	case json.Number:
		return got.String(), true
	case bool:
		return strconv.FormatBool(got), true
	}
	return "", false
}

// fill puts the values in a line, and says how many were and were not there.
func (v values) fill(line string) (out string, there, missing int) {
	out = hole.ReplaceAllStringFunc(line, func(h string) string {
		got, ok := v.at(h[1 : len(h)-1])
		if !ok {
			missing++
			return ""
		}
		there++
		return cut(word(got), maxInline)
	})
	return out, there, missing
}

// whole is a name made of values: without one of them it would be of something
// else, so it is none.
func (v values) whole(text string) string {
	out, _, missing := v.fill(text)
	if missing > 0 {
		return ""
	}
	return word(out)
}

func (v values) line(text string) string {
	out, there, missing := v.fill(text)
	if there == 0 && missing > 0 {
		return ""
	}
	return word(out)
}

// text fills several lines. One that only has a value has it as it was written;
// one whose values are all missing is not put.
func (v values) text(text string) string {
	var out []string
	for line := range strings.Lines(text) {
		line = strings.TrimRight(line, "\r\n")
		if h := hole.FindString(line); h != "" && h == strings.TrimSpace(line) {
			if got, ok := v.at(h[1 : len(h)-1]); ok {
				out = append(out, cut(strings.TrimSpace(got), maxBlock))
			}
			continue
		}
		filled, there, missing := v.fill(line)
		if there > 0 || missing == 0 {
			out = append(out, filled)
		}
	}
	return cut(message.Clean(strings.Join(out, "\n")), message.MaxBodyLen)
}

// short is a name that fits. A longer one keeps its beginning, and what tells it
// from others that begin the same.
func short(name string) string {
	r := []rune(name)
	if len(r) <= MaxWordLen {
		return name
	}
	sum := sha256.Sum256([]byte(name))
	return string(r[:MaxWordLen-33]) + " " + hex.EncodeToString(sum[:16])
}

//go:embed recipes/*.yaml
var recipeFiles embed.FS

// KnownRecipe is one that comes with Ahoy.
type KnownRecipe struct {
	ID string
	Recipe
}

// KnownRecipes returns the ones that come with Ahoy, by their id. A test reads
// them all.
var KnownRecipes = sync.OnceValue(func() []KnownRecipe {
	files, err := recipeFiles.ReadDir("recipes")
	if err != nil {
		panic(err)
	}
	out := make([]KnownRecipe, len(files))
	for i, f := range files {
		raw, err := recipeFiles.ReadFile(path.Join("recipes", f.Name()))
		if err != nil {
			panic(err)
		}
		r, err := ParseRecipe(string(raw))
		if err != nil {
			panic(f.Name() + ": " + err.Error())
		}
		out[i] = KnownRecipe{ID: strings.TrimSuffix(f.Name(), ".yaml"), Recipe: r}
	}
	return out
})

// Written is a recipe as a source keeps it: one that comes with Ahoy, by its id,
// so that it gets better with each version, or the text of another.
type Written struct {
	Known string
	Own   string
}

// None reports that there is no recipe.
func (w Written) None() bool { return w == Written{} }

// Recipe returns it, read.
func (w Written) Recipe() (Recipe, error) {
	if w.Known != "" && w.Own != "" {
		return Recipe{}, errx.Validation("send a recipe of Ahoy or one of your own, not both").WithDetail("field", "recipe")
	}
	if w.Known == "" {
		return ParseRecipe(w.Own)
	}
	all := KnownRecipes()
	i := slices.IndexFunc(all, func(k KnownRecipe) bool { return k.ID == w.Known })
	if i < 0 {
		return Recipe{}, errx.Validation("Ahoy has no recipe called "+strconv.Quote(word(w.Known))).WithDetail("field", "recipe")
	}
	return all[i].Recipe, nil
}

// Change is what is changed of a source with a recipe. What is nil stays.
type Change struct {
	Own     *string
	Events  *[]string
	SignKey *string
}

// Validate checks the input.
func (c Change) Validate() error {
	if c.Own == nil && c.Events == nil && c.SignKey == nil {
		return errx.Validation("say what to change: recipe, events or signing_key")
	}
	if c.SignKey != nil {
		return validSignKey(*c.SignKey)
	}
	return nil
}

func validSignKey(key string) error {
	if !oneLine(key, MaxSignKeyLen) {
		return errx.Validation("the signing key has between 1 and 500 characters, in one line").WithDetail("field", "signing_key")
	}
	return nil
}

// Fields names what it changes.
func (c Change) Fields() []string {
	out := []string{}
	for name, there := range map[string]bool{"recipe": c.Own != nil, "events": c.Events != nil, "signing_key": c.SignKey != nil} {
		if there {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// Apply returns s changed.
func (c Change) Apply(s Source) (Source, error) {
	if s.Recipe.None() {
		return s, errx.Validation("this connector has no recipe")
	}
	if c.Own != nil {
		if s.Recipe.Known != "" {
			return s, errx.Validation("this recipe comes with Ahoy and cannot be changed").WithDetail("field", "recipe")
		}
		s.Recipe.Own = *c.Own
	}
	r, err := s.Recipe.Recipe()
	if err != nil {
		return s, err
	}
	if c.Events != nil {
		if s.Events, err = r.choose(*c.Events); err != nil {
			return s, err
		}
	} else if c.Own != nil {
		// The ones that the new text still has.
		s.Events = slices.DeleteFunc(slices.Clone(s.Events), func(id string) bool { _, there := r.Event(id); return !there })
		if len(s.Events) == 0 {
			s.Events = r.Usual()
		}
	}
	if c.SignKey != nil {
		s.SignKey = strings.TrimSpace(*c.SignKey)
	}
	return s, nil
}

// Try is a recipe to read and, when it has a body, a delivery to see what it
// makes of it. Nothing is posted.
type Try struct {
	Recipe  Written
	Body    []byte
	Headers map[string]string // by their name in lowercase
}

// Tried is what came of it. Is says that the delivery is one of its events.
type Tried struct {
	Recipe Recipe
	Told   Told
	Is     bool
}

// Validate checks the input.
func (t Try) Validate() error {
	_, err := t.Recipe.Recipe()
	return err
}

// Run reads the recipe and the delivery.
func (t Try) Run() (Tried, error) {
	r, err := t.Recipe.Recipe()
	out := Tried{Recipe: r}
	if err != nil || len(bytes.TrimSpace(t.Body)) == 0 {
		return out, err
	}
	every := make([]string, len(r.Events))
	for i, e := range r.Events {
		every[i] = e.ID
	}
	out.Told, out.Is, err = r.Read(Send{Body: t.Body, Headers: t.Headers}, every)
	return out, err
}

// ErrNotSigned is the answer to a delivery that does not prove who sent it.
func ErrNotSigned(s Signature) error {
	return errx.Unauthorized("the signature in " + s.Header + " is not of the key of this connector")
}
