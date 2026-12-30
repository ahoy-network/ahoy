// Package plainyaml reads a YAML that a person wrote, and says what is wrong
// with it in the words of someone who does not write Go.
package plainyaml

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Decode reads the only document of raw. A field that into does not have is an
// error. Texts are the types of into, as pkg.Name, that are written as a text.
func Decode(raw []byte, into any, texts ...string) error {
	d := yaml.NewDecoder(bytes.NewReader(raw))
	d.KnownFields(true)
	if err := d.Decode(into); errors.Is(err, io.EOF) {
		return errors.New("it is empty")
	} else if err != nil {
		return errors.New(inPlainWords(err, texts))
	}
	if !errors.Is(d.Decode(new(yaml.Node)), io.EOF) {
		return errors.New("it has more than one document")
	}
	return nil
}

var (
	unknownField = regexp.MustCompile(`^(line \d+): field (.+) (not found|already set) in type \S+$`)
	wrongType    = regexp.MustCompile("(?s)^(line \\d+): cannot unmarshal !!(\\w+)(?: `(.*)`)? into (\\S+)$")
)

// inPlainWords is what the YAML library found. A text it does not know stays as
// it is.
func inPlainWords(err error, texts []string) string {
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
			said[i] = fmt.Sprintf("%s: it should be %s, not %s", p[1], expected(p[4], texts), got)
		}
	}
	return strings.Join(said, "; ")
}

func expected(goType string, texts []string) string {
	switch {
	case goType == "int", goType == "float64":
		return "a number"
	case goType == "bool":
		return "true or false"
	case goType == "string", slices.Contains(texts, goType):
		return "a text"
	case strings.HasPrefix(goType, "[]"):
		return "a list"
	default:
		return "a group of fields"
	}
}
