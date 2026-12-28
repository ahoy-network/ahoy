package person_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/person"
)

func TestProfileValidate(t *testing.T) {
	good := person.Profile{Name: " Ann ", Title: "CFO", Status: "Closing", Location: "Lima", Timezone: "America/Lima", About: "Two\nlines"}
	if err := good.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := (person.Profile{Name: "Ann"}).Validate(); err != nil {
		t.Fatalf("only the name is required: %v", err)
	}
	if err := (person.Profile{Name: "Ann 👩\u200d💻"}).Validate(); err != nil {
		t.Fatalf("an emoji may join others: %v", err)
	}
	for name, change := range map[string]func(*person.Profile){
		"no name":              func(p *person.Profile) { p.Name = "  " },
		"a long name":          func(p *person.Profile) { p.Name = strings.Repeat("ñ", 81) },
		"a long about":         func(p *person.Profile) { p.About = strings.Repeat("a", 501) },
		"a line in a title":    func(p *person.Profile) { p.Title = "a\nb" },
		"an escape in about":   func(p *person.Profile) { p.About = "a\x1b[31mb" },
		"a name turned around": func(p *person.Profile) { p.Name = "Ann\u202e" },
		"a name with nothing":  func(p *person.Profile) { p.Name = "Ann\u200b" },
		"an unknown zone":      func(p *person.Profile) { p.Timezone = "Lima" },
		"the server's zone":    func(p *person.Profile) { p.Timezone = "Local" },
		"a path as zone":       func(p *person.Profile) { p.Timezone = "../../etc/passwd" },
	} {
		p := good
		change(&p)
		if p.Validate() == nil {
			t.Errorf("%s must be refused", name)
		}
	}
}

func TestWithSaysWhatChanged(t *testing.T) {
	ann := person.Person{Profile: person.Profile{Name: "Ann", Title: "CFO"}}
	same, changed := ann.With(person.Profile{Name: " Ann ", Title: "CFO"})
	if same != ann || len(changed) != 0 {
		t.Fatalf("nothing: %+v %v", same, changed)
	}
	next, changed := ann.With(person.Profile{Name: "Ann", Status: "Away"})
	if next.NameChosen || !slices.Equal(changed, []string{"title", "status"}) {
		t.Fatalf("the same name is not a choice: %+v %v", next, changed)
	}
	if next, _ = ann.With(person.Profile{Name: "Annie"}); !next.NameChosen {
		t.Fatal("another name is the person's choice")
	}
}
