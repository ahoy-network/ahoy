package main

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"

	"go.mau.fi/whatsmeow/types"
)

// chats are the conversations that go to the channel. Everyone in it reads
// them, so those of groups have to be asked for.
type chats struct {
	direct, groups bool
	only           []string
	// hearAll says that everything of a group is for the agent. Otherwise only
	// what tags the number or answers to it is, and the rest is to be read.
	hearAll bool
}

func (c chats) take(thread string, group bool) bool {
	return (group && c.groups) || (!group && c.direct) || slices.Contains(c.only, thread)
}

// parseChats reads WHATSAPP_CHATS.
func parseChats(text string) (chats, error) {
	c, rest := chats{}, []string{}
	for part := range strings.SplitSeq(text, ",") {
		switch part = strings.TrimSpace(part); part {
		case "direct":
			c.direct = true
		case "groups":
			c.groups = true
		default:
			rest = append(rest, part)
		}
	}
	only, wrong := parseOnly(strings.Join(rest, ","))
	if len(wrong) > 0 {
		return c, fmt.Errorf("%q is not direct, groups, a number with + and its country or the id of a group", wrong[0])
	}
	c.only = only
	if !c.direct && !c.groups && len(c.only) == 0 {
		c.direct = true
	}
	return c, nil
}

// parseOnly reads numbers and ids of groups, and returns apart what is neither.
func parseOnly(text string) (only, wrong []string) {
	for part := range strings.FieldsFuncSeq(text, func(r rune) bool { return r == ',' || r == ';' || r == '\n' }) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if strings.HasSuffix(part, "@"+types.GroupServer) {
			only = append(only, part)
			continue
		}
		// Without its country, a number would be of nobody and nothing would say so.
		number, whole := strings.CutPrefix(strings.NewReplacer(" ", "", "-", "", "(", "", ")", "").Replace(part), "+")
		if !whole || len(number) < 6 || strings.Trim(number, "0123456789") != "" {
			wrong = append(wrong, part)
			continue
		}
		only = append(only, number)
	}
	return only, wrong
}

const (
	settingDirect = "direct"
	settingGroups = "groups"
	settingOnly   = "only"
	settingHears  = "group_hears"

	hearsTagged = "tagged"
	hearsAll    = "all"
)

// declared are the settings that an administrator sees in Ahoy, with what they
// have until someone changes them.
func declared(usual chats) []setting {
	only := make([]string, len(usual.only))
	for i, x := range usual.only {
		if only[i] = x; !strings.Contains(x, "@") {
			only[i] = "+" + x
		}
	}
	return []setting{
		{ID: settingDirect, Name: "Every conversation with one person", Type: "boolean", Default: strconv.FormatBool(usual.direct),
			Hint: "Everyone in the channel reads them. Turned off, only the ones below go there."},
		{ID: settingGroups, Name: "Every group", Type: "boolean", Default: strconv.FormatBool(usual.groups)},
		{ID: settingHears, Name: "In a group, the agent answers", Type: "select", Default: hearsTagged,
			Options: []option{{hearsTagged, "Only when it is tagged, or someone replies to it"}, {hearsAll, "Every message"}},
			Hint:    "Either way everything is shown in the channel, and the agent can read it."},
		{ID: settingOnly, Name: "Only these", Type: "text", Multiline: true, Default: strings.Join(only, "\n"),
			Hint: "They go to the channel even with the rest turned off. One in each line: a number with its country, such as +51 999 888 777, or the id of a group."},
	}
}

// configure says what may be configured and takes what was chosen. It returns
// the revision of it.
func (b *bridge) configure(ctx context.Context, usual chats) (int64, error) {
	got, err := b.ahoy.declare(ctx, declared(usual))
	if err != nil {
		return 0, err
	}
	return got.Revision, b.adopt(ctx, got)
}

// follow takes each change of the settings, until ctx ends.
func (b *bridge) follow(ctx context.Context, revision int64) error {
	for {
		got, err := b.ahoy.settings(ctx, revision)
		if err != nil {
			return err
		}
		if got.Revision == revision {
			continue
		}
		if err := b.adopt(ctx, got); err != nil {
			return err
		}
		revision = got.Revision
		slog.Info("The settings changed in Ahoy")
	}
}

// adopt uses the settings from now on. What cannot be read of them brings
// nothing, and is said in Ahoy.
func (b *bridge) adopt(ctx context.Context, s settings) error {
	only, wrong := parseOnly(s.Values[settingOnly])
	b.chats.Store(&chats{direct: s.Values[settingDirect] == "true", groups: s.Values[settingGroups] == "true", only: only, hearAll: s.Values[settingHears] == hearsAll})
	problems := map[string]string{}
	if len(wrong) > 0 {
		problems[settingOnly] = clip(fmt.Sprintf("%q is not a number with + and its country, nor the id of a group.", wrong[0]), 300)
	}
	return b.ahoy.complain(ctx, s.Revision, problems)
}
