package setting_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/setting"
)

func read(t *testing.T, raw string) ([]setting.Spec, error) {
	t.Helper()
	var specs []setting.Spec
	if err := json.Unmarshal([]byte(raw), &specs); err != nil {
		return nil, err
	}
	all := make([]*setting.Spec, len(specs))
	for i := range specs {
		all[i] = &specs[i]
	}
	return specs, setting.Read(all)
}

func TestWhatIsDeclaredInJSON(t *testing.T) {
	got, err := read(t, `[
		{"id": "most", "name": " At most ", "type": "number", "default": 5},
		{"id": "loud", "name": "Loud", "type": "boolean", "default": true},
		{"id": "tone", "name": "Tone", "type": "select", "options": ["Formal", {"value": "close", "name": "Friendly"}, {"value": "x"}], "default": "close"},
		{"id": "note", "name": "Note", "type": "text", "default": null}
	]`)
	if err != nil {
		t.Fatal(err)
	}
	want := []setting.Spec{
		{ID: "most", Name: "At most", Type: setting.Number, Default: "5"},
		{ID: "loud", Name: "Loud", Type: setting.Boolean, Default: "true"},
		{ID: "tone", Name: "Tone", Type: setting.Select, Options: []setting.Option{{Value: "Formal", Name: "Formal"}, {Value: "close", Name: "Friendly"}, {Value: "x", Name: "x"}}, Default: "close"},
		{ID: "note", Name: "Note", Type: setting.Text},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := read(t, string(raw)); err != nil || !reflect.DeepEqual(again, want) {
		t.Fatalf("stored and read again: %v %+v", err, again)
	}
}

func TestWhatIsNotRight(t *testing.T) {
	for raw, want := range map[string]string{
		`[{"id": "A", "name": "a", "type": "text"}]`:                                                  "setting 1: id must start",
		`[{"id": "a", "name": "a", "type": "text"}, {"id": "a", "name": "b", "type": "text"}]`:        "setting a: there are two",
		`[{"id": "a", "name": "", "type": "text"}]`:                                                   "name must have",
		`[{"id": "a", "name": "a", "type": "color"}]`:                                                 "type must be",
		`[{"id": "a", "name": "a", "type": "secret", "default": "x"}]`:                                "a secret cannot",
		`[{"id": "a", "name": "a", "type": "number", "max": 1, "default": 2}]`:                        "default is not valid",
		`[{"id": "a", "name": "a", "type": "text", "default": ["x"]}]`:                                "single value",
		`[{"id": "a", "name": "a", "type": "select", "options": [{"value": "x", "label": "The x"}]}]`: "unknown field",
	} {
		if _, err := read(t, raw); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s:\n got %v\nwant %q", raw, err, want)
		}
	}
}

func TestOneIsShownForWhatAnotherHas(t *testing.T) {
	specs, err := read(t, `[
		{"id": "groups", "name": "Groups", "type": "boolean"},
		{"id": "hears", "name": "Hears", "type": "select", "options": ["tagged", "all"], "default": "tagged", "when": {"id": "groups", "is": true}},
		{"id": "most", "name": "Most", "type": "number", "when": {"id": "hears", "is": "all"}},
		{"id": "why", "name": "Why", "type": "text", "when": {"id": "groups", "is": false}}
	]`)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		groups, hears string
		want          map[string]bool
	}{
		{"", "all", map[string]bool{"hears": true, "most": true}},
		{"true", "tagged", map[string]bool{"most": true, "why": true}},
		{"true", "all", map[string]bool{"why": true}},
	} {
		has := map[string]string{"groups": c.groups, "hears": c.hears}
		if got := setting.Hidden(specs, func(s setting.Spec) string { return has[s.ID] }); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%+v: got %v", c, got)
		}
	}
	for raw, want := range map[string]string{
		`[{"id": "a", "name": "a", "type": "text", "when": {"id": "b", "is": "true"}}, {"id": "b", "name": "b", "type": "boolean"}]`: "before it",
		`[{"id": "b", "name": "b", "type": "text"}, {"id": "a", "name": "a", "type": "text", "when": {"id": "b", "is": "x"}}]`:       "a select or a boolean",
		`[{"id": "b", "name": "b", "type": "boolean"}, {"id": "a", "name": "a", "type": "text", "when": {"id": "b", "is": "x"}}]`:    "cannot have",
	} {
		if _, err := read(t, raw); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s:\n got %v\nwant %q", raw, err, want)
		}
	}
}

func TestWhatSomeoneWrites(t *testing.T) {
	text := func(s string) *string { return &s }
	plain, filled := setting.Spec{Name: "Note", Type: setting.Text}, setting.Spec{Name: "Note", Type: setting.Text, Default: "x"}
	list, listed := setting.Spec{Name: "Only", Type: setting.List}, setting.Spec{Name: "Only", Type: setting.List, Default: "x"}
	for name, c := range map[string]struct {
		spec   setting.Spec
		given  *string
		value  string
		chosen bool
	}{
		"nothing":                         {plain, nil, "", false},
		"an empty text":                   {plain, text(""), "", false},
		"an empty one instead of another": {filled, text(""), "", true},
		"a text":                          {plain, text(" a "), "a", true},
		"an empty number":                 {setting.Spec{Name: "N", Type: setting.Number, Default: "1"}, text(""), "", false},
		"a list":                          {list, text(" a \r\n\n b c\na\n"), "a\nb c", true},
		"a list with nothing written":     {list, text("\n \n"), "", false},
		"a list that is emptied":          {listed, text(""), "", true},
	} {
		if value, chosen, err := c.spec.Take(c.given); err != nil || value != c.value || chosen != c.chosen {
			t.Errorf("%s: got %q %v %v", name, value, chosen, err)
		}
	}
	if _, chosen, err := (setting.Spec{Name: "N", Type: setting.Number}).Take(text("many")); err == nil || chosen {
		t.Error("a number that is not one was taken")
	}
	if _, chosen, err := list.Take(text("a\n" + strings.Repeat("b", setting.MaxLineLen+1))); err == nil || chosen {
		t.Error("a list with one too long was taken")
	}
}
