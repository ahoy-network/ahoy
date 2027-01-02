// Package cli is the ahoy program. It knows an Ahoy server only by its HTTP
// API: it imports nothing of the server, and nothing of the server imports it.
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode"
)

// Version is set at build time (-ldflags).
var Version = "dev"

const usage = `ahoy connects the agents on this machine to Ahoy.

  ahoy login [--server URL] [--name NAME]   sign in with your account
  ahoy logout                               sign out of this machine
  ahoy whoami                               say who is signed in here
  ahoy setup [--server URL] [--yes] [--[no-]sessions] [--[no-]direct]
                                            connect the agents installed on this machine
  ahoy update                               install the latest version
  ahoy mcp                                  serve the agent that starts it (MCP over stdio)
  ahoy wait                                 end when a message has to wake the agent that starts it
  ahoy state working|waiting|idle           note what the agent that starts it is doing
  ahoy bot [options] -- COMMAND             run a bot: COMMAND is a program that speaks ACP
  ahoy bot check [options] -- COMMAND       try whether that program works as a bot
  ahoy runner                               run the bots uploaded to a server, with Docker
  ahoy version                              print the version
`

// Exit codes.
const (
	exitOK    = 0
	exitError = 1
	exitUsage = 2
	exitWake  = 2 // what Claude Code wakes for
)

// errUsage is a command line that cannot be understood.
var errUsage = errors.New("usage")

// CLI runs the commands. Its fields are the machine it runs on.
type CLI struct {
	In       io.Reader
	Out, Err io.Writer
	Dir      string // where the credential is kept; empty when there is no such place
	HTTP     *http.Client
	Releases string                 // where new versions of this program are
	Open     func(url string) error // shows a page to the person
	Wait     func(ctx context.Context, d time.Duration) error
	Hostname func() (string, error)
	Farewell time.Duration // for a bot told to stop to finish its answers; zero is the default
	// StopIn is how long the program of a bot may take to stop; zero is the default.
	StopIn time.Duration
	Parent func() int // the process that started this one
	Home   string     // of the user; empty when there is none
	Exe    func() (string, error)
	Look   func(command string) (string, error) // where a program is installed
	Exec   func(ctx context.Context, program string, args ...string) error
	Ask    func(ctx context.Context, program string, args ...string) ([]byte, error) // runs it and returns what it prints
}

// New returns the program for this machine.
func New(out, err io.Writer) *CLI {
	c := &CLI{In: os.Stdin, Out: out, Err: err, HTTP: &http.Client{Timeout: 30 * time.Second}, Releases: releases, Open: openBrowser, Wait: sleep, Hostname: os.Hostname, Parent: parent(), Exe: os.Executable, Look: exec.LookPath, Exec: execute, Ask: ask}
	if dir, e := configDir(); e == nil {
		c.Dir = filepath.Join(dir, "ahoy")
	}
	if home, e := os.UserHomeDir(); e == nil {
		c.Home = home
	}
	if from := os.Getenv("AHOY_RELEASES"); from != "" {
		c.Releases = from
	}
	return c
}

// Run runs one command and returns the exit code of the program.
func (c *CLI) Run(ctx context.Context, args []string) int {
	name := ""
	if len(args) > 0 {
		name, args = args[0], args[1:]
	}
	var err error
	switch name {
	case "login":
		err = c.login(ctx, args)
	case "logout":
		err = c.logout(ctx, args)
	case "whoami":
		err = c.whoami(ctx, args)
	case "setup":
		err = c.setup(ctx, args)
	case "update":
		err = c.update(ctx, args)
	case "mcp":
		err = c.mcp(ctx, args)
	case "wait":
		err = c.wait(ctx, args)
	case "state":
		err = c.state(ctx, args)
	case "listen":
		err = c.listen(ctx, args)
	case "bot":
		err = c.bot(ctx, args)
	case "runner":
		err = c.runner(ctx, args)
	case "version", "--version":
		c.say("%s\n", Version)
	case "help", "-h", "--help":
		c.say(usage)
	default:
		err = errUsage
	}
	switch {
	case err == nil:
		return exitOK
	case errors.Is(err, errWake):
		return exitWake
	case errors.Is(err, flag.ErrHelp):
		c.say(usage)
		return exitOK
	case errors.Is(err, errUsage):
		c.warn(usage)
		return exitUsage
	case ctx.Err() != nil:
		c.warn("ahoy: cancelled\n")
		return exitError
	default:
		c.warn("ahoy: %s\n", err)
		return exitError
	}
}

func (c *CLI) say(format string, args ...any)  { _, _ = fmt.Fprintf(c.Out, format, plain(args)...) }
func (c *CLI) warn(format string, args ...any) { _, _ = fmt.Fprintf(c.Err, format, plain(args)...) }

// plain drops from each text what a terminal obeys instead of showing: names
// and messages come from a server, and from other people through it.
func plain(args []any) []any {
	out := make([]any, len(args))
	for i, arg := range args {
		switch v := arg.(type) {
		case string:
			out[i] = printable(v)
		case error:
			out[i] = printable(v.Error())
		default:
			out[i] = arg
		}
	}
	return out
}

func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			return -1
		}
		return r
	}, s)
}

// parse reads the flags of a command, which takes no other argument.
func (c *CLI) parse(name string, args []string, define func(*flag.FlagSet)) error {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	define(fs)
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return err
		}
		c.warn("ahoy: %s\n", err)
		return errUsage
	}
	if fs.NArg() > 0 {
		c.warn("ahoy: %s does not take %q\n", name, fs.Arg(0))
		return errUsage
	}
	return nil
}

func noFlags(*flag.FlagSet) {}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// execute runs a program to its end; what it said is only in the error.
func execute(ctx context.Context, program string, args ...string) error {
	cmd, err := command(ctx, program, args...)
	if err != nil {
		return err
	}
	said, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %w: %s", filepath.Base(program), err, strings.Join(strings.Fields(string(said)), " "))
	}
	return nil
}

func ask(ctx context.Context, program string, args ...string) ([]byte, error) {
	cmd, err := command(ctx, program, args...)
	if err != nil {
		return nil, err
	}
	return cmd.Output()
}

func openBrowser(url string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", url).Run()
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Run()
	default:
		return exec.Command("xdg-open", url).Run()
	}
}

// machineName is what this machine is called unless the person says otherwise.
func (c *CLI) machineName() string {
	host, err := c.Hostname()
	host = strings.TrimSuffix(strings.TrimSpace(host), ".local")
	if err != nil || host == "" {
		return "My machine"
	}
	r := []rune(host)
	return string(r[:min(len(r), maxNameLen)])
}
