// Package setting is what a program lets people configure: what it declares, and
// whether a value is good for it. A bot declares it in its package and a
// connector over HTTP; Ahoy makes the same form for both.
package setting

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/ahoy-network/ahoy/server/internal/errx"
)

// Limits of what is declared.
const (
	MaxNameLen   = 80
	MaxHintLen   = 300
	MaxSpecs     = 50
	MaxOptions   = 100
	MaxLineLen   = 2000     // of a value of one line, in characters
	MaxTextBytes = 64 << 10 // of a value of several lines
)

// Type is what a setting takes.
type Type string

// Types.
const (
	Text    Type = "text"
	Number  Type = "number"
	Select  Type = "select"
	Boolean Type = "boolean"
	Secret  Type = "secret" // written once, and never shown again
	List    Type = "list"   // several values, one in each line
)

// Spec is something that may be configured. Every value is a text.
type Spec struct {
	ID        string   `yaml:"id" json:"id"`
	Name      string   `yaml:"name" json:"name"`
	Hint      string   `yaml:"hint" json:"hint,omitempty"`
	Type      Type     `yaml:"type" json:"type"`
	Multiline bool     `yaml:"multiline" json:"multiline,omitempty"`
	Required  bool     `yaml:"required" json:"required,omitempty"`
	Options   []Option `yaml:"options" json:"options,omitempty"`
	Min       *float64 `yaml:"min" json:"min,omitempty"`
	Max       *float64 `yaml:"max" json:"max,omitempty"`
	// Default is what it has until someone changes it.
	Default Scalar `yaml:"default" json:"default,omitempty"`
	// When leaves it out of the form until another one has some value.
	When *When `yaml:"when" json:"when,omitempty"`
}

// When is the value that another setting, declared before, has to have.
type When struct {
	ID string `yaml:"id" json:"id"`
	Is Scalar `yaml:"is" json:"is"`
}

// Hidden returns the settings that are left out of the form, with what each has.
// They keep their value, and the program still gets it.
func Hidden(specs []Spec, value func(Spec) string) map[string]bool {
	hidden, has := map[string]bool{}, map[string]string{}
	for _, s := range specs {
		if has[s.ID] = value(s); has[s.ID] == "" && s.Type == Boolean {
			has[s.ID] = "false"
		}
		if s.When != nil && (hidden[s.When.ID] || has[s.When.ID] != string(s.When.Is)) {
			hidden[s.ID] = true
		}
	}
	return hidden
}

// Field is a setting with what it has, for the page that shows it.
type Field struct {
	Spec
	Default Scalar `json:"default"`
	Value   string `json:"value"`
	Chosen  bool   `json:"chosen"` // by a person, instead of the default
}

// Show returns s with its value. That of a secret is left out: only whether
// there is one is told.
func (s Spec) Show(value string, chosen bool) Field {
	if s.Type == Secret {
		value = ""
	}
	return Field{Spec: s, Default: s.Default, Value: value, Chosen: chosen}
}

// Option is one of the answers of a select.
type Option struct {
	Value string `json:"value"`
	Name  string `json:"name"`
}

// Scalar is a text, or a number or boolean written without quotes.
type Scalar string

var idPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,39}$`)

// Read checks what a program declares and leaves it as it is used. The error
// says which one is wrong, for who wrote it.
func Read(specs []*Spec) error {
	if len(specs) > MaxSpecs {
		return fmt.Errorf("it has more than %d settings", MaxSpecs)
	}
	ids := map[string]bool{}
	for i, s := range specs {
		if !idPattern.MatchString(s.ID) {
			return fmt.Errorf("setting %d: id must start with a letter and have lowercase letters, digits, - or _", i+1)
		}
		if ids[s.ID] {
			return fmt.Errorf("setting %s: there are two with that id", s.ID)
		}
		ids[s.ID] = true
		err := s.read()
		if err == nil {
			err = s.readWhen(specs[:i])
		}
		if err != nil {
			return fmt.Errorf("setting %s: %w", s.ID, err)
		}
	}
	return nil
}

func (s *Spec) readWhen(before []*Spec) error {
	if s.When == nil {
		return nil
	}
	i := slices.IndexFunc(before, func(b *Spec) bool { return b.ID == s.When.ID })
	if i < 0 || (before[i].Type != Select && before[i].Type != Boolean) {
		return errors.New("when needs the id of a select or a boolean that is before it")
	}
	if _, err := before[i].Check(string(s.When.Is)); err != nil {
		return fmt.Errorf("when says a value that %s cannot have", s.When.ID)
	}
	return nil
}

// line reports whether text is one line with something in it.
func line(text string, most int) bool {
	return text != "" && utf8.RuneCountInString(text) <= most && !strings.ContainsAny(text, "\r\n\x00")
}

func (s *Spec) read() error {
	s.Name = strings.TrimSpace(s.Name)
	if !line(s.Name, MaxNameLen) {
		return fmt.Errorf("name must have between 1 and %d characters, in one line", MaxNameLen)
	}
	if utf8.RuneCountInString(s.Hint) > MaxHintLen {
		return fmt.Errorf("hint has at most %d characters", MaxHintLen)
	}
	if err := s.readType(); err != nil {
		return err
	}
	if s.Default == "" {
		return nil
	}
	value, err := s.Check(string(s.Default))
	if err != nil {
		return errors.New("its default is not valid")
	}
	s.Default = Scalar(value)
	return nil
}

func (s *Spec) readType() error {
	switch s.Type {
	case Text, Number, Select, Boolean, Secret, List:
	default:
		return errors.New("type must be text, number, select, boolean, secret or list")
	}
	switch {
	case s.Multiline && s.Type != Text:
		return errors.New("only a text can be multiline")
	case (s.Min != nil || s.Max != nil) && s.Type != Number:
		return errors.New("only a number has min and max")
	case s.Min != nil && s.Max != nil && *s.Min > *s.Max:
		return errors.New("min is greater than max")
	case s.Type == Secret && s.Default != "":
		return errors.New("a secret cannot come with a default")
	case (len(s.Options) > 0) != (s.Type == Select):
		return errors.New("a select has options, and nothing else does")
	case len(s.Options) > MaxOptions:
		return fmt.Errorf("it has more than %d options", MaxOptions)
	}
	seen := map[string]bool{}
	for _, o := range s.Options {
		if !line(o.Value, MaxLineLen) || !line(o.Name, MaxNameLen) {
			return errors.New("an option is empty or too long")
		}
		if seen[o.Value] {
			return fmt.Errorf("two options have the value %q", o.Value)
		}
		seen[o.Value] = true
	}
	return nil
}

// Take reads what someone wrote for s. chosen is false when they left it to the
// default: with nil, and with an empty value where that says nothing.
func (s Spec) Take(given *string) (value string, chosen bool, err error) {
	if given == nil || (*given == "" && s.Type != Text && s.Type != List) {
		return "", false, nil
	}
	if value, err = s.Check(*given); err != nil {
		return "", false, err
	}
	// Nothing in place of nothing is what it had.
	return value, value != "" || s.Default != "", nil
}

// Check returns value as the program gets it, or why it is not valid for s.
func (s Spec) Check(value string) (string, error) {
	wrong := func(why string) (string, error) {
		return "", errx.Validation(s.Name+" "+why).WithDetail("field", s.ID)
	}
	if !utf8.ValidString(value) || strings.ContainsRune(value, 0) {
		return wrong("must be a text")
	}
	switch s.Type {
	case Number:
		n, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			return wrong("must be a number")
		}
		if s.Min != nil && n < *s.Min {
			return wrong("must be at least " + number(*s.Min))
		}
		if s.Max != nil && n > *s.Max {
			return wrong("must be at most " + number(*s.Max))
		}
		return number(n), nil
	case Boolean:
		if value != "true" && value != "false" {
			return wrong("must be true or false")
		}
	case Select:
		if !slices.ContainsFunc(s.Options, func(o Option) bool { return o.Value == value }) {
			return wrong("must be one of its options")
		}
	case List:
		var values []string
		for one := range strings.Lines(value) {
			if one = strings.TrimSpace(one); one == "" || slices.Contains(values, one) {
				continue
			}
			if !line(one, MaxLineLen) {
				return wrong("has one that is not a line of at most " + strconv.Itoa(MaxLineLen) + " characters")
			}
			values = append(values, one)
		}
		if value = strings.Join(values, "\n"); len(value) > MaxTextBytes {
			return wrong("must be at most " + strconv.Itoa(MaxTextBytes>>10) + " KB")
		}
	case Text, Secret:
		if s.Multiline {
			if len(value) > MaxTextBytes {
				return wrong("must be at most " + strconv.Itoa(MaxTextBytes>>10) + " KB")
			}
			return value, nil
		}
		value = strings.TrimSpace(value)
		if strings.ContainsAny(value, "\r\n") || utf8.RuneCountInString(value) > MaxLineLen {
			return wrong("must be one line of at most " + strconv.Itoa(MaxLineLen) + " characters")
		}
	}
	return value, nil
}

func number(n float64) string { return strconv.FormatFloat(n, 'f', -1, 64) }
