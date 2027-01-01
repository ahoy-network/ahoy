// Package botpack is the Bot packages domain: the zip a bot comes in, what it
// lets the person in charge configure, and what they chose. A bot is closed:
// what it does is code of its own, in its container. Ahoy only reads what it
// declares in bot.yaml, and shows it. A connector with code comes and runs the
// same way, with a connector.yaml.
package botpack

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/ahoy-network/ahoy/server/internal/plainyaml"
	"github.com/ahoy-network/ahoy/server/internal/setting"
)

// Limits of what a package declares.
const (
	MaxNameLen     = 80
	MaxAboutLen    = 500
	MaxPages       = 10
	MaxPathLen     = 2000
	MaxAtOnce      = 100 // conversations or environments
	MinMemoryMB    = 128
	MaxMemoryMB    = 64 << 10
	MaxCPU         = 64
	defaultMemory  = 1 << 10
	smallMemory    = 256 // of a connector
	currentVersion = 1
)

// Access is who reaches a page of a bot.
type Access string

// Accesses.
const (
	AccessOwner   Access = "owner"   // the person in charge, from Ahoy
	AccessPublic  Access = "public"  // anyone with the address; the bot decides
	AccessChannel Access = "channel" // who is in the channel of a connector, beside the conversation
)

// Beside is how a page of a bot is used beside the conversation. Without one, it
// opens in another tab.
type Beside string

// BesideShared is that the person and the bot may use it at once.
const BesideShared Beside = "shared"

// Manifest is what bot.yaml or connector.yaml declares.
type Manifest struct {
	// Kind is what the name of the file says; empty in one stored before there
	// were connectors, which is of a bot.
	Kind     Kind      `yaml:"-" json:"kind,omitempty"`
	Version  int       `yaml:"version" json:"version"`
	Name     string    `yaml:"name" json:"name"`
	About    string    `yaml:"about" json:"about"`
	Settings []Setting `yaml:"settings" json:"settings"`
	Pages    []Page    `yaml:"web" json:"web"`
	Scale    Scale     `yaml:"scale" json:"scale"`
	Size     Size      `yaml:"size" json:"size"`
	// WhileWorking is what it does with what is said while it works, unless the
	// person in charge chooses. Empty is steer.
	WhileWorking WhileWorking `yaml:"while_working" json:"while_working,omitempty"`
}

// Setting is something the person in charge may change. The bot gets its value in
// an environment variable, or as a file. The default of a file is what the
// package has in its place.
type Setting struct {
	setting.Spec `yaml:",inline"`

	Env  string `yaml:"env" json:"env,omitempty"`
	File string `yaml:"file" json:"file,omitempty"` // in the folder of the bot
}

// Page is a port of the container that gets an address on the web.
type Page struct {
	ID     string `yaml:"id" json:"id"`
	Name   string `yaml:"name" json:"name"`
	Port   int    `yaml:"port" json:"port"`
	Path   string `yaml:"path" json:"path"`
	Access Access `yaml:"access" json:"access"`
	Beside Beside `yaml:"beside" json:"beside,omitempty"`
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
	// A page is part of a name on the internet, with the number of the bot.
	pagePattern   = regexp.MustCompile(`^[a-z]([a-z0-9-]{0,18}[a-z0-9])?$`)
	envPattern    = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,99}$`)
	memoryPattern = regexp.MustCompile(`^([1-9][0-9]{0,5})([mg])$`)

	// notForSettings are the variables that decide how a container works. Those
	// that start with AHOY_ are of Ahoy.
	notForSettings = []string{"PATH", "HOME", "USER", "SHELL", "PWD", "HOSTNAME", "TMPDIR"}
)

// WhileWorking is what a bot does with what is said while it works.
type WhileWorking string

// What it does. A bot whose program takes nothing in the middle of a turn
// always waits for it to end.
const (
	WhileSteer WhileWorking = "steer" // it goes in what it is doing
	WhileQueue WhileWorking = "queue" // it waits for its turn
)

func (w WhileWorking) known() bool { return w == "" || w == WhileSteer || w == WhileQueue }

// problem is something wrong in a manifest.
type problem string

func (p problem) Error() string { return string(p) }

func invalid(format string, args ...any) error { return problem(fmt.Sprintf(format, args...)) }

// For refuses a package in a program that is something else.
func (m Manifest) For(kind Kind) error {
	switch {
	case (m.Kind == KindConnector) == (kind == KindConnector):
		return nil
	case kind == KindConnector:
		return refused("this is the package of a bot: that of a connector has a " + ConnectorFile)
	default:
		return refused("this is the package of a connector: that of a bot has a " + ManifestFile)
	}
}

// parseManifest reads the manifest of a package. textOf returns a text file of
// it, and false when there is none.
func parseManifest(kind Kind, raw []byte, textOf func(name string) (string, bool, error)) (Manifest, error) {
	m, err := readManifest(kind, raw, textOf)
	var what problem
	if errors.As(err, &what) {
		err = refused(fileOf(kind) + ": " + string(what))
	}
	return m, err
}

func readManifest(kind Kind, raw []byte, textOf func(name string) (string, bool, error)) (Manifest, error) {
	m := Manifest{Kind: kind}
	if err := plainyaml.Decode(raw, &m, "setting.Type", "botpack.Access", "botpack.Beside", "botpack.WhileWorking"); err != nil {
		return m, invalid("%s", err)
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
	if err := m.readSettings(taken, textOf); err != nil {
		return m, err
	}
	if err := m.readPages(taken); err != nil {
		return m, err
	}
	if kind == KindConnector && m.Scale != (Scale{}) {
		return m, invalid("scale is for bots: a connector runs once")
	}
	if kind == KindConnector && m.WhileWorking != "" {
		return m, invalid("while_working is for bots: a connector answers nobody")
	}
	if !m.WhileWorking.known() {
		return m, invalid("while_working must be steer or queue")
	}
	for name, r := range map[string]*Range{"conversations": &m.Scale.Conversations, "environments": &m.Scale.Environments} {
		if err := r.read(name); err != nil {
			return m, err
		}
	}
	usual := defaultMemory
	if kind == KindConnector {
		usual = smallMemory
	}
	return m, m.Size.read(usual)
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

func (m *Manifest) readSettings(taken map[string]bool, textOf func(string) (string, bool, error)) error {
	specs := make([]*setting.Spec, len(m.Settings))
	for i := range m.Settings {
		specs[i] = &m.Settings[i].Spec
	}
	if err := setting.Read(specs); err != nil {
		return invalid("%s", err)
	}
	for i := range m.Settings {
		s := &m.Settings[i]
		var err error
		switch where := "setting " + s.ID; {
		case (s.Env == "") == (s.File == ""):
			err = invalid("%s: say where it is read, with env or with file", where)
		case s.File != "":
			err = s.readFile(where, taken, textOf)
		default:
			err = variable(where, s.Env, taken)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Setting) readFile(where string, taken map[string]bool, textOf func(string) (string, bool, error)) error {
	clean := path.Clean(s.File)
	switch {
	case s.Type != setting.Text:
		return invalid("%s: only a text can go to a file", where)
	case s.Default != "":
		return invalid("%s: its default is the file of the package, not default", where)
	case !insideOf(clean) || clean == ManifestFile || clean == ConnectorFile || clean == DockerFile:
		return invalid("%s: file must be a file of the package, other than its manifest and the %s", where, DockerFile)
	case taken["file "+clean]:
		return invalid("%s: another one already uses %s", where, clean)
	}
	taken["file "+clean] = true
	s.File, s.Multiline = clean, true
	text, there, err := textOf(clean)
	if err != nil || !there {
		return err
	}
	if _, err := s.Check(text); err != nil && text != "" {
		return invalid("%s: %s must be a text of at most %d KB", where, clean, setting.MaxTextBytes>>10)
	}
	s.Default = setting.Scalar(text)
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
		if !strings.HasPrefix(p.Path, "/") || strings.HasPrefix(p.Path, "//") || label("", p.Path, MaxPathLen) != nil || strings.Contains(p.Path, `\`) {
			return invalid("%s: path must start with one /", where)
		}
		if p.Access == "" {
			p.Access = AccessOwner
		}
		switch {
		case p.Access == AccessOwner, p.Access == AccessPublic, p.Access == AccessChannel && m.Kind == KindConnector:
		case p.Access == AccessChannel:
			return invalid("%s: access channel is for connectors, because a bot is of no channel", where)
		case m.Kind == KindConnector:
			return invalid("%s: access must be owner, public or channel", where)
		default:
			return invalid("%s: access must be owner or public", where)
		}
		switch {
		case p.Beside == "":
		case m.Kind == KindConnector:
			return invalid("%s: beside is for bots: a page of a connector has access channel", where)
		case p.Access != AccessOwner:
			return invalid("%s: only a page with access owner opens beside the conversation", where)
		case p.Beside != BesideShared:
			return invalid("%s: beside must be shared; without it, the page opens in another tab", where)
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

func (s *Size) read(usual int) error {
	s.MemoryMB = usual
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
