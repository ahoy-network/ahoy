package message

import (
	"regexp"
	"strings"

	"github.com/ahoy-network/ahoy/server/internal/room"
)

// mentionPattern finds @ann and @ann/laptop, but not the @ of an email or a
// path.
var mentionPattern = regexp.MustCompile(`(?i)(?:^|[^a-z0-9_@/.-])@([a-z0-9](?:[a-z0-9-]*[a-z0-9])?(?:/[a-z0-9](?:[a-z0-9-]*[a-z0-9])?)?)`)

// Mention is someone called in a message. Handle is the one written, which
// finds it in the body even after a rename.
type Mention struct {
	room.Participant
	Handle string
}

// HasMentions reports whether body may mention someone.
func HasMentions(body string) bool { return mentionPattern.MatchString(body) }

// MentionsIn returns the members called in body, once each, in order.
func MentionsIn(body string, members []room.Profile) []Mention {
	byHandle := make(map[string]room.Participant, len(members))
	for _, m := range members {
		if m.Handle != "" {
			byHandle[m.Handle] = m.Participant()
		}
	}
	var out []Mention
	seen := map[room.Participant]bool{}
	for _, match := range mentionPattern.FindAllStringSubmatch(body, -1) {
		handle := strings.ToLower(match[1])
		who, member := byHandle[handle]
		if !member || seen[who] {
			continue
		}
		seen[who] = true
		out = append(out, Mention{Participant: who, Handle: handle})
	}
	return out
}
