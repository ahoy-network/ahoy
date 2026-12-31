package bottool_test

import (
	"strings"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/bottool"
	"github.com/ahoy-network/ahoy/server/internal/setting"
)

func remote(url, headers string) string {
	return `{"name":"com.example/warehouse","title":"Warehouse","description":"Stock.","remotes":[{"type":"sse","url":"https://old.example.com"},{"type":"streamable-http","url":"` + url + `","headers":[` + headers + `]}]}`
}

func read(t *testing.T, raw string) bottool.Offer {
	t.Helper()
	o, err := bottool.Read(raw)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func TestReadsWhatItAsksFor(t *testing.T) {
	o := read(t, remote("https://example.com/mcp", `
		{"name":"X-Api-Key","description":"Ask the\nwarehouse team.","isRequired":true,"isSecret":true},
		{"name":"X-Region","value":"{region}","variables":{"region":{"description":"Where","choices":["eu","us"],"default":"eu"}}},
		{"name":"X-Client","value":"ahoy"}`))
	if o.Title != "Warehouse" || o.Host() != "example.com" || len(o.Asks) != 2 {
		t.Fatalf("read %+v", o)
	}
	if a := o.Asks[0]; a.ID != "x-api-key" || a.Name != "X-Api-Key" || a.Hint != "Ask the warehouse team." || a.Type != setting.Secret || !a.Required {
		t.Errorf("the key: %+v", a)
	}
	if a := o.Asks[1]; a.Type != setting.Select || a.Name != "Region" || a.Default != "eu" || a.Required {
		t.Errorf("the region: %+v", a)
	}
	got := o.Fill(map[string]string{"x-api-key": "k"})
	if got["X-Api-Key"] != "k" || got["X-Region"] != "eu" || got["X-Client"] != "ahoy" {
		t.Errorf("sends %v", got)
	}
	if got := o.Fill(nil); len(got) != 2 {
		t.Errorf("without the key it sends %v", got)
	}
}

func TestAKeyGoesAsManyWantIt(t *testing.T) {
	plain := read(t, remote("https://example.com/mcp", `{"name":"Authorization","isSecret":true}`))
	if plain.Asks[0].Name != "Key" {
		t.Errorf("it is called %q", plain.Asks[0].Name)
	}
	template := read(t, remote("https://example.com/mcp", `{"name":"Authorization","value":"Bearer {smithery_api_key}","isRequired":true,"isSecret":true}`))
	if a := template.Asks[0]; a.Name != "Smithery API key" || a.Type != setting.Secret || !a.Required {
		t.Errorf("the ask: %+v", a)
	}
	for name, tc := range map[string]struct {
		o           bottool.Offer
		given, want string
	}{
		"a key":            {plain, "abc", "Bearer abc"},
		"with its word":    {plain, "Bearer abc", "Bearer abc"},
		"with another one": {plain, "Basic abc", "Basic abc"},
		"in a template":    {template, "abc", "Bearer abc"},
		"with braces":      {template, "{x}", "Bearer {x}"},
	} {
		if got := tc.o.Fill(map[string]string{tc.o.Asks[0].ID: tc.given})["Authorization"]; got != tc.want {
			t.Errorf("%s: sends %q", name, got)
		}
	}
}

func TestReadsWhatTheRegistryAnswers(t *testing.T) {
	o := read(t, `{"server":`+remote("https://example.com/mcp", "")+`,"_meta":{}}`)
	if o.Name != "com.example/warehouse" {
		t.Fatalf("read %+v", o)
	}
	// One address to sign in with a browser, and another for a key.
	o = read(t, `{"name":"a.b/c","description":"d","remotes":[{"type":"streamable-http","url":"https://x.com/login"},{"type":"streamable-http","url":"https://x.com/key","headers":[{"name":"Authorization"}]}]}`)
	if o.Address != "https://x.com/key" || o.Title != "c" {
		t.Fatalf("read %+v", o)
	}
}

func TestSaysWhatIsWrong(t *testing.T) {
	key := func(h string) string { return remote("https://example.com/mcp", h) }
	for name, tc := range map[string]struct{ raw, says string }{
		"nothing":               {"", "not valid JSON"},
		"half":                  {`{"name":`, "not valid JSON"},
		"no name":               {`{"description":"x"}`, "name"},
		"no description":        {`{"name":"a.b/c"}`, "description"},
		"no address":            {`{"name":"a.b/c","description":"d"}`, "no web address"},
		"a program":             {`{"name":"a.b/c","description":"d","packages":[{}]}`, "program to install"},
		"in the clear":          {remote("http://example.com/mcp", ""), "https://"},
		"a file":                {remote("file:///etc/passwd", ""), "not valid"},
		"with a password":       {remote("https://me:pw@example.com", ""), "not valid"},
		"an address to fill in": {remote("https://{tenant}.example.com/mcp", ""), "fill in"},
		"a header of ours":      {key(`{"name":"Host"}`), "cannot have a header"},
		"a broken header":       {key(`{"name":"X Y"}`), "cannot have a header"},
		"twice":                 {key(`{"name":"X-A"},{"name":"x-a"}`), "twice"},
		"a secret in it":        {key(`{"name":"X-A","value":"abc","isSecret":true}`), "secret written in it"},
		"two lines":             {key(`{"name":"X-A","value":"a\nb"}`), "not valid"},
		"too long":              {`{"name":"` + strings.Repeat("x", bottool.MaxDescription) + `"}`, "too long"},
	} {
		if _, err := bottool.Read(tc.raw); err == nil || !strings.Contains(err.Error(), tc.says) {
			t.Errorf("%s: %v", name, err)
		}
	}
	read(t, remote("http://127.0.0.1:9000/mcp", ""))
	read(t, remote("http://localhost:9000/mcp", ""))
}

func TestTwoAsksNeverShareAnID(t *testing.T) {
	o := read(t, remote("https://example.com/mcp", `{"name":"X-A","value":"{key} {key} {KEY}"},{"name":"X-B","value":"{key}"}`))
	got := o.Fill(map[string]string{"key": "1", "key_2": "2", "key_3": "3"})
	if len(o.Asks) != 3 || got["X-A"] != "1 1 2" || got["X-B"] != "3" {
		t.Fatalf("asks %+v, sends %v", o.Asks, got)
	}
}

func TestWhatComesWithAhoyCanBeRead(t *testing.T) {
	seen := map[string]bool{}
	for _, k := range bottool.Catalog() {
		if seen[k.Name] || !strings.HasPrefix(k.Address, "https://") {
			t.Errorf("%s: %+v", k.ID, k.Offer)
		}
		seen[k.Name] = true
		for _, a := range k.Asks {
			if a.Type != setting.Secret || a.Hint == "" {
				t.Errorf("%s asks for %+v", k.ID, a)
			}
		}
	}
	if _, err := bottool.KnownBy("nothing"); err == nil {
		t.Error("it knows nothing")
	}
}
