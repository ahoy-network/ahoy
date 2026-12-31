package cli

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"strings"
)

// The plugin of Claude Code and `ahoy mcp` talk through these notes of the chat.
const (
	noteMod     = "mod"     // the plugin can put a text in the chat
	noteSay     = "say"     // the text for it
	noteSaid    = "said"    // whether it is in the chat
	noteRefused = "refused" // the message that the chat did not take
)

// pickedUp is how many looks the plugin has to take a text.
const pickedUp = 10

// listen notes that the plugin of the chat that started it can put a text there,
// and says where its notes are.
func (c *CLI) listen(_ context.Context, args []string) error {
	if err := c.parse("listen", args, noFlags); err != nil {
		return err
	}
	agent := c.Parent()
	if err := c.note(agent, noteMod, "here"); err != nil {
		return err
	}
	c.say("%s\n", strings.TrimSuffix(c.notePath(agent, noteMod), "."+noteMod))
	return nil
}

// typesDirect reports whether what the owner wrote goes in the chat of Claude
// Code as they wrote it. Older versions of Claude Code run no such plugin.
func (c *CLI) typesDirect(agent int) bool { return c.noted(agent, noteMod) != "" && c.takesDirect() }

// claudeTalker gives it through the plugin.
func (c *CLI) claudeTalker(agent int) *talker {
	say, said := c.notePath(agent, noteSay), c.notePath(agent, noteSaid)
	doing := stateIn(c.notePath(agent, noteState))
	return &talker{cli: c, read: newClaudeReader, doing: doing, give: func(ctx context.Context, text string) (string, error) {
		_ = os.Remove(said)
		defer func() { _ = os.Remove(said) }()
		if err := replace(say, []byte(text), 0o600); err != nil {
			return "", err
		}
		still := 0
		for looks := 0; ; looks++ {
			_, err := os.Stat(say)
			there := !errors.Is(err, fs.ErrNotExist)
			switch c.noted(agent, noteSaid) {
			case "in":
				return c.noted(agent, noteLog), nil
			case "no":
				return "", errNotTaken
			}
			if there && looks >= pickedUp {
				_ = os.Remove(say)
				_ = os.Remove(c.notePath(agent, noteMod))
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
					_ = os.Remove(say)
					return "", err
				}
				return c.noted(agent, noteLog), nil // the log tells whether it got in
			}
		}
	}}
}

// keepTyping puts what the owner writes in the chat of Claude Code, for as long
// as it is open. The rest is for `ahoy wait`, and so is what the chat refuses.
func (c *CLI) keepTyping(ctx context.Context, agent int, chat string) {
	talk := c.claudeTalker(agent)
	for {
		pause := lookAgain
		if c.typesDirect(agent) {
			found, server, err := c.ask(ctx, chat, true)
			if err != nil {
				pause = tryAgain
			} else if d := found.Direct; d != nil && c.noted(agent, noteRefused) != d.Message {
				if err := talk.take(ctx, server, *d); err != nil && ctx.Err() == nil {
					_ = c.note(agent, noteRefused, d.Message)
				}
			}
		}
		if c.Wait(ctx, pause) != nil {
			return
		}
	}
}
