package cli

import (
	"context"
	"errors"
	"flag"
	"io/fs"
	"os"
	"strings"
)

// The plugin of Claude Code and `ahoy mcp` talk through these notes of the chat.
const (
	noteMod     = "mod"     // the plugin can put a text in the chat
	noteSay     = "say"     // the text for it
	noteSaid    = "said"    // whether it is in the chat
	noteNow     = "now"     // the text for it that joins the turn that runs
	noteNowSaid = "nowsaid" // whether that one is in the chat
	noteRefused = "refused" // the message that the chat did not take
)

// modSteers is what noteMod holds when the plugin knows of noteNow.
const modSteers = "steers"

// pickedUp is how many looks the plugin has to take a text.
const pickedUp = 10

// listen notes that the plugin of the chat that started it can put a text there,
// and says where its notes are.
func (c *CLI) listen(_ context.Context, args []string) error {
	var steers bool
	if err := c.parse("listen", args, func(fs *flag.FlagSet) { fs.BoolVar(&steers, "steer", false, "") }); err != nil {
		return err
	}
	agent := c.Parent()
	if agent == 0 {
		return nil // it ended already
	}
	how := "here"
	if steers {
		how = modSteers
	}
	if err := c.note(agent, noteMod, how); err != nil {
		return err
	}
	c.say("%s\n", strings.TrimSuffix(c.notePath(agent, noteMod), "."+noteMod))
	return nil
}

// typesDirect reports whether what the owner wrote goes in the chat of Claude
// Code as they wrote it. Older versions of Claude Code run no such plugin.
func (c *CLI) typesDirect(agent int) bool { return c.noted(agent, noteMod) != "" && c.takesDirect() }

// claudeTalkers are the two ways of Claude Code.
func (c *CLI) claudeTalkers(agent int) *talkers {
	t := &talkers{
		steers: func() bool { return c.typesDirect(agent) && c.noted(agent, noteMod) == modSteers },
		refuse: func(message string, _ error) { _ = c.note(agent, noteRefused, message) },
	}
	t.to = func(now bool) *talker {
		if now && !t.steers() {
			return nil
		}
		one := c.claudeTalker(agent, now)
		one.of = t
		return one
	}
	return t
}

// claudeTalker gives it through the plugin.
func (c *CLI) claudeTalker(agent int, now bool) *talker {
	toSay, wasSaid := noteSay, noteSaid
	if now {
		toSay, wasSaid = noteNow, noteNowSaid
	}
	say, said := c.notePath(agent, toSay), c.notePath(agent, wasSaid)
	doing := stateIn(c.notePath(agent, noteState))
	return &talker{cli: c, read: newClaudeReader, doing: doing, give: func(ctx context.Context, text string) (string, error) {
		drop(said)
		defer drop(said)
		if err := replace(say, []byte(text), 0o600); err != nil {
			return "", err
		}
		still := 0
		for looks := 0; ; looks++ {
			_, err := os.Stat(say)
			there := !errors.Is(err, fs.ErrNotExist)
			switch c.noted(agent, wasSaid) {
			case "in":
				return c.noted(agent, noteLog), nil
			case "no":
				return "", errNotTaken
			}
			if there && looks >= pickedUp {
				drop(say)
				drop(c.notePath(agent, noteMod))
				return "", errNotTaken
			}
			if still++; there || doing() != doingIdle {
				still = 0
			}
			if still >= stillFor {
				return c.noted(agent, noteLog), nil // a plugin loaded again says nothing: the log tells
			}
			if err := c.Wait(ctx, lookShown); err != nil {
				if there {
					drop(say)
					return "", err
				}
				return c.noted(agent, noteLog), nil // the log tells whether it got in
			}
		}
	}}
}

// keepTyping puts what the owner writes in the chat of Claude Code, for as long
// as it is open. The rest is for `ahoy wait`, and so is what the chat refuses.
func (c *CLI) keepTyping(ctx context.Context, agent int, chat string, talk *talkers) {
	ask := func(ctx context.Context) (waking, *api, error) {
		if !c.typesDirect(agent) {
			return waking{}, nil, nil
		}
		found, server, err := c.ask(ctx, chat, true)
		if err != nil || found.Direct == nil || c.noted(agent, noteRefused) == found.Direct.Message {
			return waking{}, server, err
		}
		return found, server, nil
	}
	c.keepGiving(ctx, ask, talk, func(ctx context.Context, server *api, found waking) error {
		if err := talk.to(false).take(ctx, server, *found.Direct); err != nil && ctx.Err() == nil {
			talk.refuse(found.Direct.Message, err)
		}
		return nil
	})
}
