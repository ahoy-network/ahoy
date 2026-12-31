package cli_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const exePath = `/opt/my "tools"/ahoy`

// newDesk is a machine with some agents installed, and what was run on it.
func newDesk(t *testing.T, installed ...string) (*machine, *[]string) {
	t.Helper()
	t.Setenv("CODEX_HOME", "")
	m, ran := newMachine(t), &[]string{}
	m.Home = t.TempDir()
	m.In = strings.NewReader("")
	m.Exe = func() (string, error) { return exePath, nil }
	m.Look = func(command string) (string, error) {
		if slices.Contains(installed, command) {
			return "/bin/" + command, nil
		}
		return "", errors.New("not installed")
	}
	m.Ask = func(context.Context, string, ...string) ([]byte, error) { return nil, errors.New("too old") }
	m.Exec = func(_ context.Context, program string, args ...string) error {
		*ran = append(*ran, program+" "+strings.Join(args, " "))
		return nil
	}
	return m, ran
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestSetupConnectsWhatIsInstalled(t *testing.T) {
	m, ran := newDesk(t, "claude", "codex", "rness")
	said := m.run(t, 0, "setup", "--yes")
	plugin := filepath.Join(m.Dir, "claude")
	if want := []string{
		"/bin/claude plugin marketplace add " + plugin,
		"/bin/claude plugin install ahoy@ahoy",
		"/bin/codex mcp add ahoy -- " + exePath + " mcp --wake-codex /bin/codex",
	}; !slices.Equal(*ran, want) {
		t.Fatalf("ran %q", *ran)
	}
	if !strings.Contains(said, `{ name = "ahoy", file = "plugins/ahoy.lua" }`) || !strings.Contains(said, "ahoy login") {
		t.Fatalf("it does not say what is left to do: %s", said)
	}

	var hooks struct {
		Modules []string
		Hooks   map[string][]struct {
			Hooks []struct {
				Command string
				Args    []string
				Rewake  bool `json:"asyncRewake"`
			}
		}
	}
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(plugin, "ahoy", "hooks", "hooks.json"))), &hooks); err != nil {
		t.Fatal(err)
	}
	if module := readFile(t, filepath.Join(plugin, "ahoy", "hooks", "register.js")); !slices.Equal(hooks.Modules, []string{"./register.js"}) || !strings.Contains(module, "const ahoy = \"") || strings.Contains(module, "{{") {
		t.Errorf("the module %v: %s", hooks.Modules, module)
	}
	// Without UserPromptSubmit an interrupted turn, and without StopFailure one
	// that ends in an error of the API, would leave the chat with nobody waiting.
	for _, on := range []string{"SessionStart", "UserPromptSubmit", "Stop", "StopFailure"} {
		if len(hooks.Hooks[on]) == 0 {
			t.Errorf("%s: nothing waits after it", on)
			continue
		}
		h := hooks.Hooks[on][0].Hooks[0]
		if h.Command != exePath || !slices.Equal(h.Args, []string{"wait"}) || !h.Rewake {
			t.Errorf("%s: %+v", on, h)
		}
	}
	for on, state := range map[string]string{
		"SessionStart": "idle", "UserPromptSubmit": "working", "PermissionRequest": "waiting",
		"PostToolBatch": "working", "Stop": "idle", "StopFailure": "idle", "Interrupt": "idle",
	} {
		groups := hooks.Hooks[on]
		if len(groups) == 0 {
			t.Errorf("%s: nothing notes the state", on)
			continue
		}
		h := groups[len(groups)-1].Hooks[0]
		if h.Command != exePath || !slices.Equal(h.Args, []string{"state", state}) || h.Rewake {
			t.Errorf("%s: %+v", on, h)
		}
	}
	if !strings.Contains(said, "mcp__plugin_ahoy_ahoy__*") {
		t.Errorf("it does not say how to let Claude Code use Ahoy without asking: %s", said)
	}
	lua := filepath.Join(m.Home, ".rness", "plugins", "ahoy.lua")
	if source := readFile(t, lua); !strings.Contains(source, `"/opt/my \034tools\034/ahoy"`) || strings.Contains(source, "{{") {
		t.Fatalf("the plugin: %s", source)
	}
}

func TestSetupAgainAsksForNothingNew(t *testing.T) {
	m, _ := newDesk(t, "rness")
	signIn(t, m, "https://ahoy.test", secret)
	start := filepath.Join(m.Home, ".rness", "init.lua")
	mine := `rness.plugins.setup({ { name = "ahoy", file = "plugins/ahoy.lua" } })`
	if err := os.MkdirAll(filepath.Dir(start), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(start, []byte(mine), 0o600); err != nil {
		t.Fatal(err)
	}
	if said := m.run(t, 0, "setup", "--yes"); strings.Contains(said, "Add this line") || strings.Contains(said, "ahoy login") {
		t.Fatalf("it said %s", said)
	}
	if readFile(t, start) != mine {
		t.Fatal("it changed the configuration of the person")
	}
}

func TestSetupChangesNothingUnlessThePersonAgrees(t *testing.T) {
	for reply, code := range map[string]int{"": 1, "n\n": 1, "y\n": 0} {
		m, ran := newDesk(t, "claude")
		m.In = strings.NewReader(reply)
		m.run(t, code, "setup")
		_, err := os.Stat(filepath.Join(m.Dir, "claude"))
		if agreed := code == 0; agreed != (len(*ran) > 0) || agreed != (err == nil) {
			t.Errorf("%q: ran %q, wrote: %v", reply, *ran, err == nil)
		}
	}
}

func TestSetupGoesOnWhenOneAgentFails(t *testing.T) {
	m, _ := newDesk(t, "claude", "codex")
	m.Exec = func(_ context.Context, program string, _ ...string) error {
		if program == "/bin/claude" {
			return errors.New("too old")
		}
		return nil
	}
	if said := m.run(t, 1, "setup", "--yes"); !strings.Contains(said, "Claude Code: not connected: too old") || !strings.Contains(said, "Codex: connected") {
		t.Fatalf("it said %s", said)
	}
	none, _ := newDesk(t)
	none.run(t, 1, "setup", "--yes")
}

func TestSetupAsksToShowSessions(t *testing.T) {
	for flag, want := range map[string]string{"": "true", "--no-sessions": "false"} {
		m, _ := newDesk(t, "rness")
		args := []string{"setup", "--yes"}
		if flag != "" {
			args = append(args, flag)
		}
		said := m.run(t, 0, args...)
		if got := readFile(t, filepath.Join(m.Dir, "settings.json")); !strings.Contains(got, `"show_sessions": `+want) {
			t.Errorf("%q kept %s", flag, got)
		}
		if tells := strings.Contains(said, "Only you can see it"); tells != (flag == "") {
			t.Errorf("%q said %s", flag, said)
		}
	}
	m, _ := newDesk(t, "rness")
	for _, step := range []struct{ flag, want string }{{"--no-sessions", "false"}, {"--yes", "false"}, {"--sessions", "true"}, {"--yes", "true"}} {
		m.run(t, 0, "setup", "--yes", step.flag)
		if got := readFile(t, filepath.Join(m.Dir, "settings.json")); !strings.Contains(got, `"show_sessions": `+step.want) {
			t.Errorf("after %s it keeps %s", step.flag, got)
		}
	}
	m.run(t, 2, "setup", "--sessions", "--no-sessions")
	m, _ = newDesk(t, "rness")
	m.In = strings.NewReader("n\n")
	m.run(t, 1, "setup")
	if _, err := os.Stat(filepath.Join(m.Dir, "settings.json")); err == nil {
		t.Error("it kept a choice nobody made")
	}
}

// plug makes Claude Code and Codex have the plugin of a server.
func plug(m *machine, enabled bool) {
	m.Ask = func(_ context.Context, program string, args ...string) ([]byte, error) {
		if !slices.Equal(args, []string{"plugin", "list", "--json"}) {
			return nil, errors.New("unexpected")
		}
		on := strconv.FormatBool(enabled)
		if program == "/bin/claude" {
			return []byte(`[{"id":"ahoy@ahoy","enabled":true},{"id":"ahoy@ahoy-server","enabled":` + on + `}]`), nil
		}
		return []byte(`{"installed":[{"pluginId":"ahoy@ahoy-server","enabled":` + on + `}],"available":[]}`), nil
	}
}

func TestSetupReplacesThePluginOnlyWhenThePersonSaysSo(t *testing.T) {
	const claude, codex = "/bin/claude plugin uninstall ahoy@ahoy-server", "/bin/codex plugin remove ahoy@ahoy-server"
	for _, x := range []struct {
		name, reply   string
		args          []string
		claude, codex bool // connected with the program, without the plugin
	}{
		{"nobody is asked", "", []string{"--yes"}, false, false},
		{"neither", "n\nn\n", nil, false, false},
		{"one of them", "y\nn\ny\n", nil, true, false},
		{"both", "y\ny\ny\n", nil, true, true},
	} {
		m, ran := newDesk(t, "claude", "codex")
		plug(m, true)
		m.In = strings.NewReader(x.reply)
		said := m.run(t, 0, append([]string{"setup"}, x.args...)...)
		for _, p := range []struct {
			name, unplug, add string
			want              bool
		}{
			{"Claude Code", claude, "/bin/claude plugin install ahoy@ahoy", x.claude},
			{"Codex", codex, "/bin/codex mcp add ahoy -- " + exePath + " mcp --wake-codex /bin/codex", x.codex},
		} {
			added, unplugged := slices.Index(*ran, p.add), slices.Index(*ran, p.unplug)
			if (added >= 0) != p.want || (unplugged >= 0) != p.want || added > unplugged {
				t.Errorf("%s: %s: ran %q", x.name, p.name, *ran)
			}
			if strings.Contains(said, p.name+": stays with the plugin") == p.want {
				t.Errorf("%s: %s: said %s", x.name, p.name, said)
			}
		}
	}

	m, ran := newDesk(t, "claude", "codex")
	plug(m, true)
	m.In = strings.NewReader("y\ny\nn\n")
	if m.run(t, 1, "setup"); len(*ran) != 0 {
		t.Errorf("without agreeing it ran %q", *ran)
	}
	m, ran = newDesk(t, "claude", "codex")
	plug(m, false)
	if said := m.run(t, 0, "setup", "--yes"); strings.Contains(said, "stays") || slices.Contains(*ran, claude) || slices.Contains(*ran, codex) {
		t.Errorf("a plugin that is turned off counts: %q %s", *ran, said)
	}
}

func TestThePluginStaysWhenTheProgramCannotTakeItsPlace(t *testing.T) {
	m, _ := newDesk(t, "claude")
	plug(m, true)
	m.In = strings.NewReader("y\ny\n")
	var ran []string
	m.Exec = func(_ context.Context, _ string, args ...string) error {
		ran = append(ran, strings.Join(args, " "))
		if args[1] == "install" {
			return errors.New("no space left")
		}
		return nil
	}
	if m.run(t, 1, "setup"); slices.Contains(ran, "plugin uninstall ahoy@ahoy-server") {
		t.Fatalf("it is left with nothing: %q", ran)
	}
}
