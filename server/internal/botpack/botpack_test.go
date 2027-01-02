package botpack_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/botpack"
	"github.com/ahoy-network/ahoy/server/internal/setting"
)

type entry struct {
	name, body string
	mode       fs.FileMode
}

func packed(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	for _, e := range entries {
		h := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		if e.mode != 0 {
			h.SetMode(e.mode)
		}
		w, err := z.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(e.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// bomb is a package with a file that says it is huge once unpacked.
func bomb(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	for _, e := range entries {
		w, err := z.Create(e.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(e.body)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := z.CreateRaw(&zip.FileHeader{Name: "zeros", Method: zip.Deflate, UncompressedSize64: botpack.MaxUnpackedBytes + 1}); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// bot is a package with that bot.yaml.
func bot(t *testing.T, manifest string, more ...entry) []byte {
	t.Helper()
	return packed(t, append([]entry{{name: "bot.yaml", body: manifest}, {name: "Dockerfile", body: "FROM scratch"}}, more...)...)
}

const full = `
version: 1
name: Browser
about: Reads the web
settings:
  - {id: prompt, name: Instructions, type: text, file: AGENTS.md}
  - {id: tone, name: Tone, type: select, options: [Formal, {value: close, name: Friendly}], default: close, env: TONE}
  - {id: most, name: At most, type: number, min: 1, max: 10, default: 5.0, env: MOST}
  - {id: loud, name: Loud, type: boolean, default: true, env: LOUD}
  - {id: key, name: Key, type: secret, required: true, env: API_KEY}
web:
  - {id: chrome, name: Chrome, port: 6080, path: "/vnc.html?autoconnect=1"}
  - {id: links, name: Links, port: 8000, access: public, env: LINKS_URL}
  - {id: orders, name: Orders, port: 3000, beside: shared}
  - {id: screen, name: Screen, port: 6081, beside: {turns: {time_limit: 5m, bot_can_ask: false}}}
scale:
  conversations: {default: 2, max: 4}
size: {memory: 2g, cpu: 0.5}
`

func TestWhatAPackageDeclares(t *testing.T) {
	one, ten := 1.0, 10.0
	want := botpack.Manifest{
		Kind: botpack.KindBot, Version: 1, Name: "Browser", About: "Reads the web",
		Settings: []botpack.Setting{
			{Spec: setting.Spec{ID: "prompt", Name: "Instructions", Type: "text", Multiline: true, Default: "Be brief.\n"}, File: "AGENTS.md"},
			{Spec: setting.Spec{ID: "tone", Name: "Tone", Type: "select", Options: []setting.Option{{Value: "Formal", Name: "Formal"}, {Value: "close", Name: "Friendly"}}, Default: "close"}, Env: "TONE"},
			{Spec: setting.Spec{ID: "most", Name: "At most", Type: "number", Min: &one, Max: &ten, Default: "5"}, Env: "MOST"},
			{Spec: setting.Spec{ID: "loud", Name: "Loud", Type: "boolean", Default: "true"}, Env: "LOUD"},
			{Spec: setting.Spec{ID: "key", Name: "Key", Type: "secret", Required: true}, Env: "API_KEY"},
		},
		Pages: []botpack.Page{
			{ID: "chrome", Name: "Chrome", Port: 6080, Path: "/vnc.html?autoconnect=1", Access: "owner"},
			{ID: "links", Name: "Links", Port: 8000, Path: "/", Access: "public", Env: "LINKS_URL"},
			{ID: "orders", Name: "Orders", Port: 3000, Path: "/", Access: "owner", Beside: botpack.Beside{Mode: "shared"}},
			{ID: "screen", Name: "Screen", Port: 6081, Path: "/", Access: "owner", Beside: botpack.Beside{Mode: "turns", Turns: botpack.Turns{Minutes: 5}}},
		},
		Scale: botpack.Scale{Conversations: botpack.Range{Default: 2, Max: 4}, Environments: botpack.Range{Default: 1, Max: 1}},
		Size:  botpack.Size{Memory: "2g", MemoryMB: 2048, CPU: 0.5},
	}
	guide := entry{name: "AGENTS.md", body: "Be brief.\n"}
	inFolder := packed(t, entry{name: "browser/", mode: fs.ModeDir | 0o755}, entry{name: "browser/bot.yaml", body: full}, entry{name: "browser/Dockerfile", body: "FROM scratch"},
		entry{name: "browser/AGENTS.md", body: guide.body}, entry{name: "__MACOSX/browser/._bot.yaml", body: "x"}, entry{name: "browser/.DS_Store", body: "x"})
	for name, content := range map[string][]byte{"at the root": bot(t, full, guide), "in a folder": inFolder} {
		got, err := botpack.Read(content)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n got %+v\nwant %+v", name, got, want)
		}
	}
}

func TestHowAPageIsUsedBesideTheConversation(t *testing.T) {
	usual := botpack.Turns{Minutes: 10, BotCanAsk: true}
	for written, want := range map[string]botpack.Beside{
		"":                                      {},
		"beside: shared":                        {Mode: botpack.BesideShared},
		"beside: turns":                         {Mode: botpack.BesideTurns, Turns: usual},
		"beside: {turns: }":                     {Mode: botpack.BesideTurns, Turns: usual},
		"beside: {turns: {time_limit: 60m}}":    {Mode: botpack.BesideTurns, Turns: botpack.Turns{Minutes: 60, BotCanAsk: true}},
		"beside: {turns: {bot_can_ask: false}}": {Mode: botpack.BesideTurns, Turns: botpack.Turns{Minutes: 10}},
	} {
		m, err := botpack.Read(bot(t, "{version: 1, name: x, web: [{id: a, name: a, port: 8000, "+written+"}]}"))
		if err != nil || m.Pages[0].Beside != want {
			t.Errorf("%q: got %+v, %v", written, m.Pages, err)
			continue
		}
		// As it is stored, which has to read what was stored before too.
		raw, err := json.Marshal(m)
		var back botpack.Manifest
		if err != nil || json.Unmarshal(raw, &back) != nil || back.Pages[0].Beside != want {
			t.Errorf("%q: stored as %s and read as %+v, %v", written, raw, back.Pages, err)
		}
	}
	var before botpack.Page
	if err := json.Unmarshal([]byte(`{"id":"a","beside":"shared"}`), &before); err != nil || before.Beside.Mode != botpack.BesideShared {
		t.Errorf("one stored before there were turns: %+v, %v", before, err)
	}
}

func TestWhatThePersonChoosesOfTheTurns(t *testing.T) {
	read := func(beside string) botpack.Manifest {
		m, err := botpack.Read(bot(t, "{version: 1, name: x, web: [{id: a, name: a, port: 8000, beside: "+beside+"}]}"))
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	at, by := time.Now(), identity.NewUserID()
	s := botpack.Setup{}.Install(identity.NewBotPackageID(), read("turns"), at)
	if got, ok := s.Turns(); !ok || got != (botpack.Turns{Minutes: 10, BotCanAsk: true}) {
		t.Fatalf("as the package says: %+v %v", got, ok)
	}
	minutes, no := 25, false
	chosen, changed, err := s.Configure(by, botpack.Configure{TurnMinutes: &minutes, BotCanAsk: &no}, at)
	if got, _ := chosen.Turns(); err != nil || got != (botpack.Turns{Minutes: 25}) || len(changed) != 2 {
		t.Fatalf("%+v %v %v", got, changed, err)
	}
	if chosen.Revision != s.Revision {
		t.Error("the bot does not start again for this")
	}
	if got, _ := chosen.Install(identity.NewBotPackageID(), read("{turns: {time_limit: 3m}}"), at).Turns(); got != (botpack.Turns{Minutes: 25}) {
		t.Errorf("another version keeps it: %+v", got)
	}
	gone := chosen.Install(identity.NewBotPackageID(), read("shared"), at)
	if _, ok := gone.Turns(); ok || gone.TurnMinutes != 0 || gone.BotCanAsk != nil {
		t.Errorf("without turns nothing is left: %+v", gone)
	}
	if _, _, err := gone.Configure(by, botpack.Configure{TurnMinutes: &minutes}, at); err == nil {
		t.Error("there are no turns to choose about")
	}
	for _, wrong := range []int{-1, 61} {
		if _, _, err := s.Configure(by, botpack.Configure{TurnMinutes: &wrong}, at); err == nil {
			t.Errorf("%d minutes", wrong)
		}
	}
	zero := 0
	if back, _, err := chosen.Configure(by, botpack.Configure{TurnMinutes: &zero}, at); err != nil || back.TurnMinutes != 0 {
		t.Errorf("back to the package: %+v %v", back, err)
	}
}

func TestAPackageThatIsNotRight(t *testing.T) {
	fine := entry{name: "bot.yaml", body: "{version: 1, name: x}"}
	docker := entry{name: "Dockerfile", body: "FROM scratch"}
	for name, c := range map[string]struct {
		content []byte
		want    string
	}{
		"not a zip":         {[]byte("hello"), "must be a zip"},
		"too large":         {make([]byte, botpack.MaxBytes+1), "20 MB"},
		"no manifest":       {packed(t, docker), "needs a bot.yaml"},
		"no Dockerfile":     {packed(t, fine), "needs a Dockerfile"},
		"empty Dockerfile":  {packed(t, fine, entry{name: "Dockerfile", body: " \n"}), "Dockerfile must have"},
		"two folders":       {packed(t, entry{name: "a/bot.yaml", body: fine.body}, entry{name: "b/Dockerfile", body: "x"}), "needs a bot.yaml"},
		"out of its folder": {packed(t, fine, docker, entry{name: "../evil", body: "x"}), "outside of its folder"},
		"absolute":          {packed(t, fine, docker, entry{name: "/etc/evil", body: "x"}), "outside of its folder"},
		"a path of Windows": {packed(t, fine, docker, entry{name: `..\evil`, body: "x"}), "outside of its folder"},
		"a link":            {packed(t, fine, docker, entry{name: "l", body: "/etc/passwd", mode: fs.ModeSymlink | 0o777}), "has a link"},
		"twice":             {packed(t, fine, docker, docker), "same file twice"},
		"a bomb":            {bomb(t, fine, docker), "200 MB"},
	} {
		if _, err := botpack.Read(c.content); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", name, err, c.want)
		}
	}
}

func TestAManifestThatIsNotRight(t *testing.T) {
	setting := func(s string) string { return "{version: 1, name: x, settings: [" + s + "]}" }
	web := func(s string) string { return "{version: 1, name: x, web: [" + s + "]}" }
	for manifest, want := range map[string]string{
		"# nothing":                        "empty",
		"name: [":                          "bot.yaml",
		"{version: 1, name: x}\n---\n{}":   "more than one document",
		"{name: x}":                        "version must be 1",
		"{version: 1}":                     "name must have",
		"{version: 1, name: x, model: y}":  `line 1: there is no field "model" here`,
		"{version: 1, name: x, name: y}":   "already defined",
		"{version: one, name: x}":          `it should be a number, not "one"`,
		"{version: 1, name: [x]}":          "it should be a text, not a list",
		"{version: 1, name: x, web: 8080}": `it should be a list, not "8080"`,
		"{version: 1, name: x, scale: 3}":  `it should be a group of fields, not "3"`,
		"{version: 1, name: x, settings: [{id: a, required: maybe}]}":                                                       `it should be true or false, not "maybe"`,
		"{version: 1, name: x, size: {cpu: 1, disk: 2}}":                                                                    `no field "disk"`,
		"{version: 1, name: x, scale: {environments: {default: 3, max: 2}}}":                                                "environments goes from",
		"{version: 1, name: x, while_working: stop}":                                                                        "while_working must be steer or queue",
		"{version: 1, name: x, scale: {conversations: {default: -1}}}":                                                      "conversations goes from",
		"{version: 1, name: x, size: {memory: lots}}":                                                                       "512m or 2g",
		"{version: 1, name: x, size: {memory: 1m}}":                                                                         "memory goes from",
		"{version: 1, name: x, size: {cpu: .nan}}":                                                                          "cpu goes from",
		setting("{id: A, name: a, type: text, env: A}"):                                                                     "id must start",
		setting("{id: a, name: a, type: text, env: A}, {id: a, name: b, type: text, env: B}"):                               "two with that id",
		setting("{id: a, name: a, type: text, env: A}, {id: b, name: b, type: text, env: A}"):                               "already uses A",
		setting("{id: a, name: a, type: color, env: A}"):                                                                    "type must be",
		setting("{id: a, name: a, type: text}"):                                                                             "with env or with file",
		setting("{id: a, name: a, type: text, env: A, file: b}"):                                                            "with env or with file",
		setting("{id: a, name: a, type: text, env: AHOY_TOKEN}"):                                                            "cannot be used",
		setting("{id: a, name: a, type: text, env: LD_PRELOAD}"):                                                            "cannot be used",
		setting("{id: a, name: a, type: text, env: PATH}"):                                                                  "cannot be used",
		setting("{id: a, name: a, type: text, env: 'A=B'}"):                                                                 "env must be a name",
		setting("{id: a, name: a, type: text, file: ../x}"):                                                                 "must be a file of the package",
		setting("{id: a, name: a, type: text, file: Dockerfile}"):                                                           "must be a file of the package",
		setting("{id: a, name: a, type: secret, file: x}"):                                                                  "only a text can go to a file",
		setting("{id: a, name: a, type: secret, env: A, default: x}"):                                                       "secret cannot come",
		setting("{id: a, name: a, type: select, env: A}"):                                                                   "a select has options",
		setting("{id: a, name: a, type: select, env: A, options: [x, x]}"):                                                  "two options",
		setting("{id: a, name: a, type: select, env: A, options: [x], default: y}"):                                         "default is not valid",
		setting("{id: a, name: a, type: number, env: A, max: 1, default: 2}"):                                               "default is not valid",
		setting("{id: a, name: a, type: number, env: A, min: 2, max: 1}"):                                                   "min is greater",
		web("{id: a, name: a, port: 80}"):                                                                                   "port must be",
		web("{id: a, name: a, port: 8000}, {id: b, name: b, port: 8000}"):                                                   "port must be",
		web("{id: a, name: a, port: 8000, path: '//evil.test'}"):                                                            "path must start",
		web("{id: a, name: a, port: 8000, access: all}"):                                                                    "access must be",
		web("{id: a, name: a, port: 8000, access: channel}"):                                                                "is for connectors",
		web("{id: a, name: a, port: 8000, beside: tab}"):                                                                    "beside must be shared or turns",
		web("{id: a, name: a, port: 8000, beside: {shared: {}}}"):                                                           "beside is shared, turns, or turns with its fields",
		web("{id: a, name: a, port: 8000, beside: [turns]}"):                                                                "beside is shared, turns, or turns with its fields",
		web("{id: a, name: a, port: 8000, beside: {turns: {time_limit: 0m}}}"):                                              "time_limit must be such as 10m",
		web("{id: a, name: a, port: 8000, beside: {turns: {time_limit: 1h}}}"):                                              "time_limit must be such as 10m",
		web("{id: a, name: a, port: 8000, beside: {turns: {time_limit: 61m}}}"):                                             "time_limit goes from 1m to 60m",
		web("{id: a, name: a, port: 8000, beside: {turns: {bot_can_ask: 'yes'}}}"):                                          "bot_can_ask must be true or false",
		web("{id: a, name: a, port: 8000, beside: {turns: {mode: x}}}"):                                                     "field mode not found in turns",
		web("{id: a, name: a, port: 8000, access: public, beside: shared}"):                                                 "only a page with access owner",
		web("{id: a, name: a, port: 8000, access: public, beside: turns}"):                                                  "only a page with access owner",
		web("{id: a, name: a, port: 8000, beside: turns}, {id: b, name: b, port: 8001, beside: {turns: {time_limit: 5m}}}"): "says the same of them",
	} {
		if _, err := botpack.Read(bot(t, manifest)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s:\n got %v\nwant %q", manifest, err, want)
		}
	}
}

func TestAConnectorComesTheSameWay(t *testing.T) {
	docker := entry{name: "Dockerfile", body: "FROM scratch"}
	with := func(manifest string) entry { return entry{name: "app/connector.yaml", body: manifest} }
	const small = "{version: 1, name: Bookings, settings: [{id: key, name: Key, type: secret, env: API_KEY}]}"
	content := packed(t, with(small), entry{name: "app/Dockerfile", body: "FROM scratch"})
	m, err := botpack.Read(content)
	if err != nil || m.Kind != botpack.KindConnector || m.Size.MemoryMB != 256 || m.Scale.Environments.Max != 1 || len(m.Settings) != 1 {
		t.Fatalf("got %+v, %v", m, err)
	}
	if text, err := botpack.ManifestOf(content); err != nil || text != small {
		t.Errorf("as it was written: %q, %v", text, err)
	}
	if m.For(botpack.KindConnector) != nil || m.For(botpack.KindBot) == nil || (botpack.Manifest{}).For(botpack.KindBot) != nil || (botpack.Manifest{}).For(botpack.KindConnector) == nil {
		t.Error("a package is only for what it says")
	}
	for name, c := range map[string]struct {
		content []byte
		want    string
	}{
		"both":     {packed(t, docker, entry{name: "bot.yaml", body: small}, entry{name: "connector.yaml", body: small}), "a bot.yaml and a connector.yaml"},
		"scale":    {packed(t, docker, entry{name: "connector.yaml", body: "{version: 1, name: x, scale: {environments: {default: 2, max: 2}}}"}), "connector.yaml: scale is for bots"},
		"its name": {packed(t, docker, entry{name: "connector.yaml", body: "{version: 1}"}), "connector.yaml: name must have"},
		"beside":   {packed(t, docker, entry{name: "connector.yaml", body: "{version: 1, name: x, web: [{id: a, name: a, port: 8000, beside: shared}]}"}), "connector.yaml: web a: beside is for bots"},
	} {
		if _, err := botpack.Read(c.content); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", name, err, c.want)
		}
	}
}

func TestATextLargerThanAValueIsNoDefault(t *testing.T) {
	manifest := "{version: 1, name: x, settings: [{id: a, name: a, type: text, file: a.md}]}"
	if _, err := botpack.Read(bot(t, manifest, entry{name: "a.md", body: strings.Repeat("a", setting.MaxTextBytes)})); err != nil {
		t.Errorf("one that fits: %v", err)
	}
	for _, body := range []string{strings.Repeat("a", setting.MaxTextBytes+1), "\xff\xfe"} {
		if _, err := botpack.Read(bot(t, manifest, entry{name: "a.md", body: body})); err == nil || !strings.Contains(err.Error(), "must be a text of at most") {
			t.Errorf("got %v", err)
		}
	}
	if m, err := botpack.Read(bot(t, manifest)); err != nil || m.Settings[0].Default != "" {
		t.Errorf("a file the package does not have is empty: %+v, %v", m, err)
	}
}

func TestAPageHasAnAddressOfItsOwn(t *testing.T) {
	site, err := botpack.NewSite("https://*.Bots.example.com:8443")
	if err != nil || !site.Has() || !site.Secure() {
		t.Fatalf("%+v %v", site, err)
	}
	at := botpack.PlacePage{Program: identity.ProgramOf(identity.NewWorkspaceID()), Page: "one-time-links", Place: 12}
	address := site.Address(at)
	host, _ := strings.CutPrefix(address, "https://")
	if label, _, _ := strings.Cut(host, "."); len(label) > 63 {
		t.Errorf("%s is too long for a name", label)
	}
	for _, h := range []string{host, strings.ToUpper(host)} {
		if got, ok := site.Read(h); !ok || got != at {
			t.Errorf("%s: got %+v %v", h, got, ok)
		}
	}
	name, _, _ := strings.Cut(host, ":")
	if site.HostOf(name) != host || !site.Holds(host) || !site.Holds("www.bots.example.com:8443") || site.Holds("127.0.0.1:8090") {
		t.Errorf("%s is not told apart", name)
	}
	id := strings.ReplaceAll(at.Program.String(), "-", "")
	for _, bad := range []string{"", ".bots.example.com:8443", "bots.example.com:8443", "chrome-1-" + id + ".elsewhere.com", "chrome-1-" + id + ".bots.example.com", "1-" + id + ".bots.example.com:8443",
		"chrome-01-" + id + ".bots.example.com:8443", "chrome-0-" + id + ".bots.example.com:8443", "chrome-1-" + id[1:] + ".bots.example.com:8443", "chrome-1-" + at.Program.String() + ".bots.example.com:8443"} {
		if got, ok := site.Read(bad); ok {
			t.Errorf("%q is %+v", bad, got)
		}
	}
	none, err := botpack.NewSite("")
	if _, ok := none.Read(host); err != nil || none.Has() || ok || none.Holds(host) {
		t.Error("a server without pages has some")
	}
}

func TestAPublicPageIsOffUntilItIsTurnedOn(t *testing.T) {
	m := botpack.Manifest{Pages: []botpack.Page{{ID: "screen", Access: botpack.AccessOwner}, {ID: "links", Access: botpack.AccessPublic}}}
	s := botpack.Setup{Manifest: m}
	if !s.Serves(m.Pages[0]) || s.Serves(m.Pages[1]) {
		t.Error("only the one for the person in charge is on")
	}
	on, changed, err := s.Configure(identity.NewUserID(), botpack.Configure{Published: map[string]bool{"links": true}}, time.Now())
	if err != nil || len(changed) != 1 || on.Revision != 1 || !on.Serves(m.Pages[1]) {
		t.Fatalf("got %+v %v %v", on, changed, err)
	}
	if _, changed, _ = on.Configure(identity.NewUserID(), botpack.Configure{Published: map[string]bool{"links": true}}, time.Now()); len(changed) != 0 {
		t.Error("nothing changed")
	}
	for _, id := range []string{"screen", "other"} {
		if _, _, err := s.Configure(identity.NewUserID(), botpack.Configure{Published: map[string]bool{id: true}}, time.Now()); err == nil {
			t.Errorf("%s cannot be turned on", id)
		}
	}
	if next := on.Install(identity.NewBotPackageID(), m, time.Now()); !next.Published["links"] {
		t.Error("another version turned it off")
	}
	m.Pages[1].Access = botpack.AccessOwner
	if next := on.Install(identity.NewBotPackageID(), m, time.Now()); next.Published["links"] {
		t.Error("it is no longer public")
	}
}

// TestTheExamplesAreRight reads the ones of the repository as if they were
// uploaded.
func TestTheExamplesAreRight(t *testing.T) {
	folders, err := filepath.Glob("../../../examples/bots/*")
	if err != nil || len(folders) == 0 {
		t.Fatal("there are none", err)
	}
	for _, folder := range folders {
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		if err := errors.Join(z.AddFS(os.DirFS(folder)), z.Close()); err != nil {
			t.Fatal(err)
		}
		if _, err := botpack.Read(b.Bytes()); err != nil {
			t.Errorf("%s: %v", folder, err)
		}
	}
}
