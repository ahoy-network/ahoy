package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"
	"unicode"

	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"
)

const reactTool = "react"

// tools are what an agent may do besides answering, if whoever is in charge of
// it says so.
var tools = []tool{{
	Name:        reactTool,
	Description: "React with an emoji to the message you are attending to, as people do in WhatsApp. They see it on their message. It does not take the place of an answer that they need. Another emoji replaces the one before, and an empty one takes it out.",
	Input: map[string]any{
		"type":                 "object",
		"properties":           map[string]any{"emoji": map[string]any{"type": "string", "description": "one emoji, such as 👍"}},
		"required":             []string{"emoji"},
		"additionalProperties": false,
	},
	For: "customer",
}}

// problem is why a call was not done, for the agent to read.
type problem string

func (p problem) Error() string { return string(p) }

// do does what an agent asks for, and says what came of it.
func (b *bridge) do(ctx context.Context, p phone, c call) error {
	result, why := "Done.", ""
	if err := b.use(ctx, p, c); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var known problem
		if why = "WhatsApp did not take it"; errors.As(err, &known) {
			why = string(known)
		} else {
			slog.Warn("WhatsApp did not take what an agent asked for", "tool", c.Tool, "error", err)
		}
	}
	if err := b.ahoy.done(ctx, c.ID, result, why); err != nil && final(err) {
		return err
	}
	return nil
}

func (b *bridge) use(ctx context.Context, p phone, c call) error {
	if c.Tool != reactTool {
		return problem("there is no such tool")
	}
	var with struct {
		Emoji *string `json:"emoji"`
	}
	if json.Unmarshal(c.Arguments, &with) != nil || with.Emoji == nil {
		return problem("say in emoji which one")
	}
	emoji := strings.TrimSpace(*with.Emoji)
	if !isEmoji(emoji) {
		return problem("emoji is one emoji, and no text")
	}
	at, known, err := b.store.originOf(ctx, c.Caller.Message)
	if err != nil {
		return err
	}
	if !known {
		return problem("there is no message of WhatsApp here to react to")
	}
	to, err := types.ParseJID(at.Chat)
	if err != nil {
		return err
	}
	key := &waCommon.MessageKey{RemoteJID: &at.Chat, FromMe: proto.Bool(false), ID: &at.Message}
	if to.Server == types.GroupServer {
		key.Participant = &at.Sender
	}
	return b.send(ctx, p, to, idOf(c.ID, 0), &waE2E.Message{ReactionMessage: &waE2E.ReactionMessage{
		Key: key, Text: &emoji, SenderTimestampMS: proto.Int64(time.Now().UnixMilli()),
	}})
}

// isEmoji reports whether text may be a reaction; an empty one takes it out.
func isEmoji(text string) bool {
	if text == "" {
		return true
	}
	symbol := false
	for _, r := range text {
		if unicode.IsLetter(r) || unicode.IsSpace(r) || unicode.IsControl(r) {
			return false
		}
		symbol = symbol || r > unicode.MaxLatin1
	}
	return symbol && len(text) <= 64 // a family or a flag takes some 30
}
