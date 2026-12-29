// Package botpack is the Bot packages domain: the zip a bot comes in, what it
// lets the person in charge configure, and what they chose. A bot is closed:
// what it does is code of its own, in its container. Ahoy only reads what it
// declares in bot.yaml, and shows it.
package botpack

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"go.yaml.in/yaml/v3"
)

// Limits of what a package declares.
const (
	MaxNameLen     = 80
	MaxAboutLen    = 500
	MaxHintLen     = 300
	MaxSettings    = 50
	MaxOptions     = 100
	MaxPages       = 10
	MaxLineLen     = 2000     // of a value of one line, in characters
	MaxTextBytes   = 64 << 10 // of a value of several lines
	MaxAtOnce      = 100      // conversations or environments
	MinMemoryMB    = 128
	MaxMemoryMB    = 64 << 10
	MaxCPU         = 64
	defaultMemory  = 1 << 10
	currentVersion = 1
)

// Type is what a setting takes.
type Type string

// Types.
const (
	TypeText    Type = "text"
	TypeNumber  Type = "number"
	TypeSelect  Type = "select"
	TypeBoolean Type = "boolean"
	TypeSecret  Type = "secret" // written once, and never shown again
)

// Access is who reaches a page of a bot.
type Access string

// Accesses.
const (
	AccessOwner  Access = "owner"  // the person in charge, from Ahoy
	AccessPublic Access = "public" // anyone with the address; the bot decides
)

// Manifest is what bot.yaml declares.
type Manifest struct {
	Version  int       `yaml:"version" json:"version"`
	Name     string    `yaml:"name" json:"name"`
	About    string    `yaml:"about" json:"about"`
	Settings []Setting `yaml:"settings" json:"settings"`
	Pages    []Page    `yaml:"web" json:"web"`
	Scale    Scale     `yaml:"scale" json:"scale"`
	Size     Size      `yaml:"size" json:"size"`
}

// Setting is something the person in charge may change. Every value is a text,
// which is how the bot gets it: in an environment variable, or as a file.
type Setting struct {
	ID        string   `yaml:"id" json:"id"`
	Name      string   `yaml:"name" json:"name"`
	Hint      string   `yaml:"hint" json:"hint,omitempty"`
	Type      Type     `yaml:"type" json:"type"`
	Multiline bool     `yaml:"multiline" json:"multiline,omitempty"`
	Required  bool     `yaml:"required" json:"required,omitempty"`
	Options   []Option `yaml:"options" json:"options,omitempty"`
	Min       *float64 `yaml:"min" json:"min,omitempty"`
	Max       *float64 `yaml:"max" json:"max,omitempty"`
	// Default is what it has until someone changes it. That of a file is what
	// the package has in its place.
	Default Scalar `yaml:"default" json:"default,omitempty"`
	Env     string `yaml:"env" json:"env,omitempty"`
	File    string `yaml:"file" json:"file,omitempty"` // in the folder of the bot
}

// Scalar is a text, or a number or boolean written without quotes.
type Scalar string

// UnmarshalYAML takes any scalar as it was written.
func (s *Scalar) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.ScalarNode {
		return fmt.Errorf("line %d: a default is a single value", n.Line)
	}
	if n.Tag != "!!null" {
		*s = Scalar(n.Value)
	}
	return nil
}

// Option is one of the answers of a select.
type Option struct {
	Value string `json:"value"`
	Name  string `json:"name"`
}

// UnmarshalYAML takes a value alone, which is its own name, or both.
func (o *Option) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		o.Value, o.Name = n.Value, n.Value
		return nil
	}
	if n.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: an option is a value, or a value and its name", n.Line)
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		switch key, value := n.Content[i], n.Content[i+1]; {
		case value.Kind != yaml.ScalarNode:
			return fmt.Errorf("line %d: %s of an option is a single value", value.Line, key.Value)
		case key.Value == "value":
			o.Value = value.Value
		case key.Value == "name":
			o.Name = value.Value
		default:
			return fmt.Errorf("line %d: field %s not found in an option", key.Line, key.Value)
		}
	}
	if o.Name == "" {
		o.Name = o.Value
	}
	return nil
}

// Page is a port of the container that gets an address on the web.
type Page struct {
	ID     string `yaml:"id" json:"id"`
	Name   string `yaml:"name" json:"name"`
	Port   int    `yaml:"port" json:"port"`
	Path   string `yaml:"path" json:"path"`
	Access Access `yaml:"access" json:"access"`
	Env    string `yaml:"env" json:"env,omitempty"` // where the bot is told its address
}

// Scale is how much a bot does at once. The package proposes it, and the person
// in charge decides in Ahoy.
type Scale struct {
	Conversations Range `yaml:"conversations" json:"conversations"` // in each environment
	Environments  Range `yaml:"environments" json:"environments"`   // containers of the bot
}

// Range is a number to start with and the most it can be.
type Range struct {
	Default int `yaml:"default" json:"default"`
	Max     int `yaml:"max" json:"max"`
}

// Size is what each container may use.
type Size struct {
	Memory   string  `yaml:"memory" json:"-"` // 512m or 2g
	MemoryMB int     `yaml:"-" json:"memory_mb"`
	CPU      float64 `yaml:"cpu" json:"cpu"`
}

var (
	idPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,39}$`)
	// A page is part of a name on the internet, with the number of the bot.
	pagePattern   = regexp.MustCompile(`^[a-z]([a-z0-9-]{0,18}[a-z0-9])?$`)
	envPattern    = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,99}$`)
	memoryPattern = regexp.MustCompile(`^([1-9][0-9]{0,5})([mg])$`)

	// notForSettings are the variables that decide how a container works. Those
	// that start with AHOY_ are of Ahoy.
	notForSettings = []string{"PATH", "HOME", "USER", "SHELL", "PWD", "HOSTNAME", "TMPDIR"}
)

func invalid(format string, args ...any) error {
	return errx.Validation(ManifestFile+": "+fmt.Sprintf(format, args...)).WithDetail("field", "package")
}

// parseManifest reads bot.yaml. fileOf returns a text file of the package, and
// false when there is none.
func parseManifest(raw []byte, fileOf func(name string) (string, bool, error)) (Manifest, error) {
	var m Manifest
	d := yaml.NewDecoder(bytes.NewReader(raw))
	d.KnownFields(true)
	if err := d.Decode(&m); errors.Is(err, io.EOF) {
		return m, invalid("it is empty")
	} else if err != nil {
		return m, invalid("%s", inPlainWords(err))
	}
	if !errors.Is(d.Decode(new(yaml.Node)), io.EOF) {
		return m, invalid("it has more than one document")
	}
	if m.Version != currentVersion {
		return m, invalid("version must be %d", currentVersion)
	}
	m.Name, m.About = strings.TrimSpace(m.Name), strings.TrimSpace(m.About)
	if err := label("name", m.Name, MaxNameLen); err != nil {
		return m, err
	}
	if utf8.RuneCountInString(m.About) > MaxAboutLen {
		return m, invalid("about has at most %d characters", MaxAboutLen)
	}
	taken := map[string]bool{}
	if err := m.readSettings(taken, fileOf); err != nil {
		return m, err
	}
	if err := m.readPages(taken); err != nil {
		return m, err
	}
	for name, r := range map[string]*Range{"conversations": &m.Scale.Conversations, "environments": &m.Scale.Environments} {
		if err := r.read(name); err != nil {
			return m, err
		}
	}
	return m, m.Size.read()
}

var (
	unknownField = regexp.MustCompile(`^(line \d+): field (.+) (not found|already set) in type \S+$`)
	wrongType    = regexp.MustCompile("(?s)^(line \\d+): cannot unmarshal !!(\\w+)(?: `(.*)`)? into (\\S+)$")
)

// inPlainWords is what the YAML library found, for someone who writes a
// bot.yaml and not Go. A text it does not know stays as it is.
func inPlainWords(err error) string {
	var several *yaml.TypeError
	if !errors.As(err, &several) {
		return strings.TrimPrefix(err.Error(), "yaml: ")
	}
	said := make([]string, len(several.Errors))
	for i, text := range several.Errors {
		said[i] = text
		if p := unknownField.FindStringSubmatch(text); p != nil {
			said[i] = fmt.Sprintf("%s: there is no field %q here", p[1], p[2])
			if p[3] == "already set" {
				said[i] = fmt.Sprintf("%s: %q is written twice", p[1], p[2])
			}
		} else if p := wrongType.FindStringSubmatch(text); p != nil {
			got := map[string]string{"map": "fields", "seq": "a list"}[p[2]]
			if got == "" {
				got = strconv.Quote(p[3])
			}
			said[i] = fmt.Sprintf("%s: it should be %s, not %s", p[1], expected(p[4]), got)
		}
	}
	return strings.Join(said, "; ")
}

func expected(goType string) string {
	switch {
	case goType == "int", goType == "float64":
		return "a number"
	case goType == "bool":
		return "true or false"
	case goType == "string", goType == "botpack.Type", goType == "botpack.Access":
		return "a text"
	case strings.HasPrefix(goType, "[]"):
		return "a list"
	default:
		return "a group of fields"
	}
}

func label(field, text string, most int) error {
	if text == "" || utf8.RuneCountInString(text) > most || strings.ContainsAny(text, "\r\n\x00") {
		return invalid("%s must have between 1 and %d characters, in one line", field, most)
	}
	return nil
}

// variable checks a name of an environment variable and takes it.
func variable(where, name string, taken map[string]bool) error {
	switch {
	case !envPattern.MatchString(name):
		return invalid("%s: env must be a name such as MY_SETTING", where)
	case strings.HasPrefix(name, "AHOY_"), strings.HasPrefix(name, "LD_"), slices.Contains(notForSettings, name):
		return invalid("%s: %s cannot be used, choose another env", where, name)
	case taken[name]:
		return invalid("%s: another one already uses %s", where, name)
	}
	taken[name] = true
	return nil
}

func (m *Manifest) readSettings(taken map[string]bool, fileOf func(string) (string, bool, error)) error {
	if len(m.Settings) > MaxSettings {
		return invalid("it has more than %d settings", MaxSettings)
	}
	ids := map[string]bool{}
	for i := range m.Settings {
		s := &m.Settings[i]
		where := fmt.Sprintf("setting %d", i+1)
		if !idPattern.MatchString(s.ID) {
			return invalid("%s: id must start with a letter and have lowercase letters, digits, - or _", where)
		}
		where = "setting " + s.ID
		if ids[s.ID] {
			return invalid("%s: there are two with that id", where)
		}
		ids[s.ID] = true
		if err := s.read(where, taken, fileOf); err != nil {
			return err
		}
	}
	return nil
}

func (s *Setting) read(where string, taken map[string]bool, fileOf func(string) (string, bool, error)) error {
	s.Name = strings.TrimSpace(s.Name)
	if err := label(where+": name", s.Name, MaxNameLen); err != nil {
		return err
	}
	if utf8.RuneCountInString(s.Hint) > MaxHintLen {
		return invalid("%s: hint has at most %d characters", where, MaxHintLen)
	}
	if err := s.readType(where); err != nil {
		return err
	}
	switch {
	case (s.Env == "") == (s.File == ""):
		return invalid("%s: say where the bot reads it, with env or with file", where)
	case s.File != "":
		return s.readFile(where, taken, fileOf)
	}
	if err := variable(where, s.Env, taken); err != nil {
		return err
	}
	if s.Default == "" {
		return nil
	}
	value, err := s.Check(string(s.Default))
	if err != nil {
		return invalid("%s: its default is not valid", where)
	}
	s.Default = Scalar(value)
	return nil
}

func (s *Setting) readType(where string) error {
	switch s.Type {
	case TypeText, TypeNumber, TypeSelect, TypeBoolean, TypeSecret:
	default:
		return invalid("%s: type must be text, number, select, boolean or secret", where)
	}
	switch {
	case s.Multiline && s.Type != TypeText:
		return invalid("%s: only a text can be multiline", where)
	case (s.Min != nil || s.Max != nil) && s.Type != TypeNumber:
		return invalid("%s: only a number has min and max", where)
	case s.Min != nil && s.Max != nil && *s.Min > *s.Max:
		return invalid("%s: min is greater than max", where)
	case s.Type == TypeSecret && s.Default != "":
		return invalid("%s: a secret cannot come in the package", where)
	case (len(s.Options) > 0) != (s.Type == TypeSelect):
		return invalid("%s: a select has options, and nothing else does", where)
	case len(s.Options) > MaxOptions:
		return invalid("%s: it has more than %d options", where, MaxOptions)
	}
	seen := map[string]bool{}
	for _, o := range s.Options {
		if label("", o.Value, MaxLineLen) != nil || label("", o.Name, MaxNameLen) != nil {
			return invalid("%s: an option is empty or too long", where)
		}
		if seen[o.Value] {
			return invalid("%s: two options have the value %q", where, o.Value)
		}
		seen[o.Value] = true
	}
	return nil
}

func (s *Setting) readFile(where string, taken map[string]bool, fileOf func(string) (string, bool, error)) error {
	clean := path.Clean(s.File)
	switch {
	case s.Type != TypeText:
		return invalid("%s: only a text can go to a file", where)
	case s.Default != "":
		return invalid("%s: its default is the file of the package, not default", where)
	case !insideOf(clean) || clean == ManifestFile || clean == DockerFile:
		return invalid("%s: file must be a file of the package, other than %s and %s", where, ManifestFile, DockerFile)
	case taken["file "+clean]:
		return invalid("%s: another one already uses %s", where, clean)
	}
	taken["file "+clean] = true
	s.File, s.Multiline = clean, true
	text, there, err := fileOf(clean)
	if err != nil || !there {
		return err
	}
	if _, err := s.Check(text); err != nil && text != "" {
		return invalid("%s: %s must be a text of at most %d KB", where, clean, MaxTextBytes>>10)
	}
	s.Default = Scalar(text)
	return nil
}

func (m *Manifest) readPages(taken map[string]bool) error {
	if len(m.Pages) > MaxPages {
		return invalid("it has more than %d in web", MaxPages)
	}
	ids, ports := map[string]bool{}, map[int]bool{}
	for i := range m.Pages {
		p := &m.Pages[i]
		where := fmt.Sprintf("web %d", i+1)
		if !pagePattern.MatchString(p.ID) || ids[p.ID] {
			return invalid("%s: id must be unique, start with a letter and have at most 20 lowercase letters, digits or -", where)
		}
		ids[p.ID], where = true, "web "+p.ID
		p.Name = strings.TrimSpace(p.Name)
		if err := label(where+": name", p.Name, MaxNameLen); err != nil {
			return err
		}
		if p.Port < 1024 || p.Port > 65535 || ports[p.Port] {
			return invalid("%s: port must be between 1024 and 65535, and of nobody else", where)
		}
		ports[p.Port] = true
		if p.Path == "" {
			p.Path = "/"
		}
		if !strings.HasPrefix(p.Path, "/") || strings.HasPrefix(p.Path, "//") || label("", p.Path, MaxLineLen) != nil || strings.Contains(p.Path, `\`) {
			return invalid("%s: path must start with one /", where)
		}
		if p.Access == "" {
			p.Access = AccessOwner
		}
		if p.Access != AccessOwner && p.Access != AccessPublic {
			return invalid("%s: access must be owner or public", where)
		}
		if p.Env != "" {
			if err := variable(where, p.Env, taken); err != nil {
				return err
			}
		}
	}
	return nil
}

// read fills in what is missing: one, unless the package says more.
func (r *Range) read(name string) error {
	if r.Default == 0 {
		r.Default = 1
	}
	if r.Max == 0 {
		r.Max = r.Default
	}
	if r.Default < 1 || r.Max < r.Default || r.Max > MaxAtOnce {
		return invalid("scale: %s goes from 1 to %d, and its default is not above its max", name, MaxAtOnce)
	}
	return nil
}

func (s *Size) read() error {
	s.MemoryMB = defaultMemory
	if s.Memory != "" {
		parts := memoryPattern.FindStringSubmatch(strings.ToLower(s.Memory))
		if parts == nil {
			return invalid("size: memory must be such as 512m or 2g")
		}
		s.MemoryMB, _ = strconv.Atoi(parts[1])
		if parts[2] == "g" {
			s.MemoryMB <<= 10
		}
	}
	if s.MemoryMB < MinMemoryMB || s.MemoryMB > MaxMemoryMB {
		return invalid("size: memory goes from %dm to %dg", MinMemoryMB, MaxMemoryMB>>10)
	}
	if s.CPU == 0 {
		s.CPU = 1
	}
	if !(s.CPU >= 0.1 && s.CPU <= MaxCPU) {
		return invalid("size: cpu goes from 0.1 to %d", MaxCPU)
	}
	return nil
}
