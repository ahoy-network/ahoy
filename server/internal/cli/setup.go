package cli

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

//go:embed setup/ahoy.lua
var rnessPlugin string

//go:embed setup/ahoy.js
var claudePlugin string

// waitTimeout is how many seconds Claude Code lets a waiter run.
const waitTimeout = 7 * 24 * 60 * 60

// showsSessions is what the person accepts besides.
const showsSessions = `You can follow your agents from the web or your phone (recommended). While you
look at one, this machine sends its session: what you and it say, and which tools
it uses and what for, not what they run or return. Only you can see it, and the
server does not keep it. --no-sessions turns it off.
`

// takesDirect is what the person accepts for the programs that can do it.
const takesDirect = `What you write to your own agent from Ahoy goes straight into its session, as if
you typed it here, and Ahoy keeps its answer (recommended). --no-direct turns it
off.
`

// serverPlugin is the plugin that an Ahoy server gives, which connects a program
// without this one. With both, one hides the other.
const serverPlugin = "ahoy@ahoy-server"

// harness is a program people talk to their agent in.
type harness struct {
	name    string
	command string
	does    string // what setting it up changes, for the person to accept
	setUp   func(ctx context.Context, program, exe string) (after string, err error)
	plugged func(ctx context.Context, program string) bool // whether it uses serverPlugin; nil when there is none for it
	unplug  []string                                       // takes that plugin out
}

func (c *CLI) harnesses() []harness {
	return []harness{
		{"Claude Code", "claude", "install the plugin \"ahoy\", kept in " + c.claudeDir(), c.setUpClaude, c.claudePlugged, []string{"plugin", "uninstall", serverPlugin}},
		{"rness", "rness", "write " + c.rnessPath(), c.setUpRness, nil, nil},
		{"Codex", "codex", "add the MCP server \"ahoy\"", c.setUpCodex, c.codexPlugged, []string{"plugin", "remove", serverPlugin}},
	}
}

// setup connects the agents installed on this machine, after signing in to
// server when it is given and it is not signed in there. Doing it again leaves
// everything as doing it once. A program that uses the plugin of a server keeps
// it, unless the person says otherwise.
func (c *CLI) setup(ctx context.Context, args []string) error {
	var yes, show, private, direct, noDirect bool
	var server string
	if err := c.parse("setup", args, func(fs *flag.FlagSet) {
		fs.StringVar(&server, "server", "", "")
		fs.BoolVar(&yes, "yes", false, "")
		fs.BoolVar(&show, "sessions", false, "")
		fs.BoolVar(&private, "no-sessions", false, "")
		fs.BoolVar(&direct, "direct", false, "")
		fs.BoolVar(&noDirect, "no-direct", false, "")
	}); err != nil {
		return err
	}
	if show && private || direct && noDirect {
		return errUsage
	}
	kept, chosen := c.settings() // setting up again keeps the choices
	if !show && !private {
		private = chosen && !kept.ShowSessions
	}
	if direct || noDirect || kept.Direct == nil {
		on := !noDirect
		kept.Direct = &on
	}
	if _, err := c.path(); err != nil {
		return err
	}
	var before credential
	if server != "" {
		var err error
		if server, before, err = c.toSignIn(ctx, server); err != nil {
			return err
		}
	}
	exe, _, err := c.self()
	if err != nil {
		return err
	}
	type found struct {
		harness
		program string
		plugged bool
	}
	var here []found
	for _, h := range c.harnesses() {
		if program, err := c.Look(h.command); err == nil {
			here = append(here, found{h, program, h.plugged != nil && h.plugged(ctx, program)})
		}
	}
	if len(here) == 0 {
		return errors.New("neither Claude Code, rness nor Codex is installed here")
	}
	in := bufio.NewReader(c.In)
	var plugged []string
	here = slices.DeleteFunc(here, func(h found) bool {
		if !h.plugged {
			return false
		}
		if !yes && c.agreed(in, h.name+" is connected with the plugin of Ahoy. Connect it with this program instead?") {
			return false
		}
		plugged = append(plugged, h.name)
		return true
	})
	for _, name := range plugged {
		c.say("%s: stays with the plugin of Ahoy; `ahoy setup` can change it\n", name)
	}
	if len(here) == 0 {
		return nil
	}
	if server != "" && before.Server != "" && before.Server != server {
		c.say("This machine is signed in to %s. Your agents here will leave it for %s.\n", before.Server, server)
	}
	c.say("This will connect to Ahoy:\n")
	for _, h := range here {
		c.say("  %s: %s\n", h.name, h.does)
		if h.plugged {
			c.say("    and take out the plugin \"%s\"\n", serverPlugin)
		}
	}
	if private {
		c.say("It will not show their sessions on the web; --sessions turns that on.\n")
	} else {
		c.say(showsSessions)
	}
	if *kept.Direct {
		c.say(takesDirect)
	} else {
		c.say("What you write to them from Ahoy will reach them as a notice; --direct turns on the rest.\n")
	}
	if !yes && !c.agreed(in, "Go on?") {
		return errors.New("nothing was changed")
	}
	if server != "" {
		if err := c.signIn(ctx, server, c.machineName(), before); err != nil {
			return err
		}
	}
	kept.ShowSessions = !private
	if err := c.saveSettings(kept); err != nil {
		return err
	}
	failed := false
	for _, h := range here {
		after, err := h.setUp(ctx, h.program, exe)
		if err == nil && h.plugged {
			err = c.Exec(ctx, h.program, h.unplug...)
		}
		if err != nil {
			failed = true
			c.warn("%s: not connected: %s\n", h.name, err)
			continue
		}
		c.say("%s: connected\n", h.name)
		for line := range strings.Lines(after) {
			c.say("  %s\n", line)
		}
	}
	if _, err := c.load(); errors.Is(err, errSignedOut) {
		c.say("Now sign in with `ahoy login`.\n")
	}
	c.say("Open a new chat and ask your agent to connect to one of your workspaces.\n")
	if failed {
		return errors.New("some agents were not connected")
	}
	return nil
}

// toSignIn returns the server to sign in to, or none when this machine already
// is, and the sign-in there was.
func (c *CLI) toSignIn(ctx context.Context, server string) (string, credential, error) {
	server, err := serverURL(server)
	if err != nil {
		return "", credential{}, err
	}
	before, err := c.load()
	if errors.Is(err, errSignedOut) {
		return server, before, nil
	}
	if err != nil || before.Server != server {
		return server, before, err
	}
	err = c.api(server, before.Secret).call(ctx, http.MethodGet, "/auth/device", nil, nil)
	if isStatus(err, http.StatusUnauthorized) {
		return server, before, nil
	}
	return "", before, err
}

func (c *CLI) agreed(in *bufio.Reader, question string) bool {
	c.say("%s [y/N] ", question)
	line, _ := in.ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true
	}
	return false
}

func (c *CLI) claudeDir() string { return filepath.Join(c.Dir, "claude") }

// setUpClaude installs a plugin that Claude Code reads from its folder: it
// brings the MCP server and the hooks without touching the person's settings.
func (c *CLI) setUpClaude(ctx context.Context, program, exe string) (string, error) {
	const about = "Your agent in Ahoy"
	wait := []any{map[string]any{"hooks": []any{map[string]any{
		"type": "command", "command": exe, "args": []string{"wait"}, "asyncRewake": true, "timeout": waitTimeout,
	}}}}
	// A waiter ends when it wakes the agent, and the turn it starts may end in
	// three ways. Claude Code says so of two of them; for the third, a person who
	// interrupts it, another waiter starts with the turn.
	hooks := map[string][]any{"SessionStart": wait, "UserPromptSubmit": wait, "Stop": wait, "StopFailure": wait}
	// PermissionRequest covers questions and plans too. Naming ExitPlanMode in a
	// matcher would take the sidebar of /plan away. A compaction starts a session
	// in the middle of a turn, so it says nothing of the state.
	for _, on := range []struct{ event, matcher, state string }{
		{"SessionStart", "startup|resume|clear", doingIdle},
		{"UserPromptSubmit", "", doingWork},
		{"PermissionRequest", "", doingWait},
		{"Notification", "permission_prompt", doingWait},
		{"Elicitation", "", doingWait},
		{"ElicitationResult", "", doingWork},
		{"PostToolBatch", "", doingWork},
		{"Stop", "", doingIdle},
		{"StopFailure", "", doingIdle},
		{"Interrupt", "", doingIdle},
	} {
		group := map[string]any{"hooks": []any{map[string]any{
			"type": "command", "command": exe, "args": []string{"state", on.state}, "timeout": noteTimeout,
		}}}
		if on.matcher != "" {
			group["matcher"] = on.matcher
		}
		hooks[on.event] = append(slices.Clone(hooks[on.event]), group)
	}
	for path, content := range map[string]any{
		".claude-plugin/marketplace.json": map[string]any{
			"name": "ahoy", "description": about, "owner": map[string]any{"name": "Ahoy"},
			"plugins": []any{map[string]any{"name": "ahoy", "source": "./ahoy", "description": about}},
		},
		"ahoy/.claude-plugin/plugin.json": map[string]any{
			"name": "ahoy", "version": "1.0.0", "description": about, "author": map[string]any{"name": "Ahoy"},
		},
		"ahoy/.mcp.json":        map[string]any{"mcpServers": map[string]any{"ahoy": map[string]any{"command": exe, "args": []string{"mcp"}}}},
		"ahoy/hooks/hooks.json": map[string]any{"hooks": hooks, "modules": []string{"./register.js"}},
	} {
		raw, err := json.MarshalIndent(content, "", "  ")
		if err != nil {
			return "", err
		}
		if err := replace(filepath.Join(c.claudeDir(), filepath.FromSlash(path)), append(raw, '\n'), 0o600); err != nil {
			return "", err
		}
	}
	self, err := json.Marshal(exe)
	if err != nil {
		return "", err
	}
	module := strings.Replace(claudePlugin, "{{exe}}", string(self), 1)
	if err := replace(filepath.Join(c.claudeDir(), "ahoy", "hooks", "register.js"), []byte(module), 0o600); err != nil {
		return "", err
	}
	if err := c.Exec(ctx, program, "plugin", "marketplace", "add", c.claudeDir()); err != nil {
		return "", err
	}
	if err := c.Exec(ctx, program, "plugin", "install", "ahoy@ahoy"); err != nil {
		return "", err
	}
	return "Claude Code asks before it uses each Ahoy tool. To let it answer by itself, allow \"mcp__plugin_ahoy_ahoy__*\" in /permissions.", nil
}

// claudePlugged reports whether Claude Code uses the plugin of a server. One
// that cannot say so is too old for it.
func (c *CLI) claudePlugged(ctx context.Context, program string) bool {
	var there []struct {
		ID      string
		Enabled bool
	}
	raw, err := c.Ask(ctx, program, "plugin", "list", "--json")
	if err != nil || json.Unmarshal(raw, &there) != nil {
		return false
	}
	for _, p := range there {
		if p.ID == serverPlugin && p.Enabled {
			return true
		}
	}
	return false
}

// codexPlugged is claudePlugged for Codex.
func (c *CLI) codexPlugged(ctx context.Context, program string) bool {
	var there struct {
		Installed []struct {
			ID      string `json:"pluginId"`
			Enabled bool
		}
	}
	raw, err := c.Ask(ctx, program, "plugin", "list", "--json")
	if err != nil || json.Unmarshal(raw, &there) != nil {
		return false
	}
	for _, p := range there.Installed {
		if p.ID == serverPlugin && p.Enabled {
			return true
		}
	}
	return false
}

// setUpCodex adds the MCP server; adding it again replaces it.
func (c *CLI) setUpCodex(ctx context.Context, program, exe string) (string, error) {
	args := []string{"mcp", "add", "ahoy"}
	if home := os.Getenv("CODEX_HOME"); home != "" {
		args = append(args, "--env", "CODEX_HOME="+home) // Codex does not pass it on
	}
	return "", c.Exec(ctx, program, append(args, "--", exe, "mcp", "--wake-codex", program)...)
}

func (c *CLI) rnessPath() string { return filepath.Join(c.Home, ".rness", "plugins", "ahoy.lua") }

// setUpRness writes the plugin. Its list of plugins is code of the person's, so
// they add the line.
func (c *CLI) setUpRness(_ context.Context, _, exe string) (string, error) {
	if c.Home == "" {
		return "", errors.New("this user has no home directory")
	}
	source := strings.NewReplacer("{{exe}}", luaString(exe), "{{chats}}", luaString(filepath.Join(c.Dir, "chats"))).Replace(rnessPlugin)
	if err := replace(c.rnessPath(), []byte(source), 0o600); err != nil {
		return "", err
	}
	start := filepath.Join(c.Home, ".rness", "init.lua")
	if raw, err := os.ReadFile(start); err == nil && strings.Contains(string(raw), "plugins/ahoy.lua") {
		return "", nil
	}
	return "Add this line to rness.plugins.setup in " + start + ":\n" + `{ name = "ahoy", file = "plugins/ahoy.lua" },`, nil
}

func luaString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, x := range []byte(s) {
		if x < ' ' || x == '"' || x == '\\' || x == 0x7f {
			fmt.Fprintf(&b, `\%03d`, x)
			continue
		}
		b.WriteByte(x)
	}
	b.WriteByte('"')
	return b.String()
}
