package botpack

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/ahoy-network/ahoy/server/internal/errx"
)

// Check returns value as the bot gets it, or why it is not valid for s.
func (s Setting) Check(value string) (string, error) {
	wrong := func(why string) (string, error) {
		return "", errx.Validation(s.Name+" "+why).WithDetail("field", s.ID)
	}
	if !utf8.ValidString(value) || strings.ContainsRune(value, 0) {
		return wrong("must be a text")
	}
	switch s.Type {
	case TypeNumber:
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
	case TypeBoolean:
		if value != "true" && value != "false" {
			return wrong("must be true or false")
		}
	case TypeSelect:
		if !slices.ContainsFunc(s.Options, func(o Option) bool { return o.Value == value }) {
			return wrong("must be one of its options")
		}
	case TypeText, TypeSecret:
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
