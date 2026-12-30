package main

import (
	"fmt"
	"mime"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
)

const (
	maxName  = 80
	maxTitle = 200
	maxQuote = 200
)

// clip shortens a text to that many characters.
func clip(text string, most int) string {
	if r := []rune(text); len(r) > most {
		return string(r[:most-1]) + "…"
	}
	return text
}

// line is a name that someone chose, in one line and without what is not seen.
func line(text string, most int) string {
	text = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			return -1
		}
		return r
	}, text)
	return clip(strings.Join(strings.Fields(text), " "), most)
}

// media is the file of a message.
type media struct {
	of   whatsmeow.DownloadableMessage
	what string // for people: photo, voice message
	name string
	size int64
}

// extension of a type that WhatsApp sends. The mime package depends on what
// the machine has.
func extension(kind string) string {
	kind, _, _ = mime.ParseMediaType(kind)
	switch kind {
	case "image/jpeg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "image/webp":
		return ".webp"
	case "audio/ogg":
		return ".ogg"
	case "audio/mpeg":
		return ".mp3"
	case "audio/mp4", "audio/aac":
		return ".m4a"
	case "video/mp4":
		return ".mp4"
	case "video/3gpp":
		return ".3gp"
	case "application/pdf":
		return ".pdf"
	}
	return ""
}

// mediaOf returns the file of a message, or nil.
func mediaOf(m *waE2E.Message) *media {
	switch {
	case m.GetImageMessage() != nil:
		x := m.GetImageMessage()
		return &media{x, "photo", "photo" + extension(x.GetMimetype()), int64(x.GetFileLength())}
	case m.GetVideoMessage() != nil:
		x := m.GetVideoMessage()
		return &media{x, "video", "video" + extension(x.GetMimetype()), int64(x.GetFileLength())}
	case m.GetPtvMessage() != nil:
		x := m.GetPtvMessage()
		return &media{x, "video", "video" + extension(x.GetMimetype()), int64(x.GetFileLength())}
	case m.GetAudioMessage() != nil:
		x := m.GetAudioMessage()
		what := "audio"
		if x.GetPTT() {
			what = "voice message"
		}
		return &media{x, what, strings.ReplaceAll(what, " ", "-") + extension(x.GetMimetype()), int64(x.GetFileLength())}
	case m.GetStickerMessage() != nil:
		x := m.GetStickerMessage()
		return &media{x, "sticker", "sticker" + extension(x.GetMimetype()), int64(x.GetFileLength())}
	case m.GetDocumentMessage() != nil:
		x := m.GetDocumentMessage()
		name := x.GetFileName()
		if name == "" {
			name = x.GetTitle()
		}
		name = line(path.Base(strings.ReplaceAll(name, `\`, "/")), 150)
		if name == "" || name == "." || name == "/" || name == ".." {
			name = "document" + extension(x.GetMimetype())
		}
		return &media{x, "document", name, int64(x.GetFileLength())}
	}
	return nil
}

// textOf returns what a message says, and "" for one that says nothing to a
// person: a reaction, or what the programs of WhatsApp tell each other.
func textOf(m *waE2E.Message) string {
	var text string
	switch {
	case m.GetConversation() != "":
		text = m.GetConversation()
	case m.GetExtendedTextMessage() != nil:
		text = m.GetExtendedTextMessage().GetText()
	case m.GetImageMessage() != nil:
		text = m.GetImageMessage().GetCaption()
	case m.GetVideoMessage() != nil:
		text = m.GetVideoMessage().GetCaption()
	case m.GetDocumentMessage() != nil:
		text = m.GetDocumentMessage().GetCaption()
	case m.GetLocationMessage() != nil:
		x := m.GetLocationMessage()
		text = strings.TrimSpace(line(x.GetName()+" "+x.GetAddress(), 300) + fmt.Sprintf("\nhttps://maps.google.com/?q=%.6f,%.6f", x.GetDegreesLatitude(), x.GetDegreesLongitude()))
	case m.GetContactMessage() != nil:
		text = contactOf(m.GetContactMessage())
	case m.GetContactsArrayMessage() != nil:
		var all []string
		for _, c := range m.GetContactsArrayMessage().GetContacts() {
			all = append(all, contactOf(c))
		}
		text = strings.Join(all, "\n")
	case m.GetPollCreationMessage() != nil, m.GetPollCreationMessageV2() != nil, m.GetPollCreationMessageV3() != nil, m.GetLiveLocationMessage() != nil,
		m.GetEventMessage() != nil, m.GetGroupInviteMessage() != nil, m.GetOrderMessage() != nil, m.GetProductMessage() != nil:
		text = "[Something that only WhatsApp shows]"
	}
	return strings.TrimSpace(text)
}

var phoneOfCard = regexp.MustCompile(`(?m)^TEL[^:\r\n]*:([^\r\n]+)`)

func contactOf(c *waE2E.ContactMessage) string {
	out := "[Contact] " + line(c.GetDisplayName(), maxName)
	for _, tel := range phoneOfCard.FindAllStringSubmatch(c.GetVcard(), 5) {
		out += " " + line(tel[1], 40)
	}
	return out
}

// contextsOf returns what WhatsApp says around a message: what it answers to, and
// whom it tags.
func contextsOf(m *waE2E.Message) []*waE2E.ContextInfo {
	return []*waE2E.ContextInfo{
		m.GetExtendedTextMessage().GetContextInfo(), m.GetImageMessage().GetContextInfo(), m.GetVideoMessage().GetContextInfo(),
		m.GetDocumentMessage().GetContextInfo(), m.GetAudioMessage().GetContextInfo(), m.GetStickerMessage().GetContextInfo(),
	}
}

// addresses reports whether a message tags one of those accounts, or answers to
// something that it wrote.
func addresses(m *waE2E.Message, own ...types.JID) bool {
	is := func(raw string) bool {
		j, err := types.ParseJID(raw)
		return err == nil && slices.ContainsFunc(own, func(o types.JID) bool { return same(j.ToNonAD(), o.ToNonAD()) })
	}
	return slices.ContainsFunc(contextsOf(m), func(c *waE2E.ContextInfo) bool {
		return slices.ContainsFunc(c.GetMentionedJID(), is) || c.GetStanzaID() != "" && is(c.GetParticipant())
	})
}

// quoteOf returns what a message answers to, as a quote.
func quoteOf(m *waE2E.Message) string {
	for _, c := range contextsOf(m) {
		q := c.GetQuotedMessage()
		if q == nil {
			continue
		}
		text := line(textOf(q), maxQuote)
		if f := mediaOf(q); text == "" && f != nil {
			text = "[" + f.what + "]"
		}
		if text != "" {
			return "> " + text + "\n\n"
		}
	}
	return ""
}

var (
	codeSpan = regexp.MustCompile("(?s)```.*?```|`[^`\n]+`")
	heading  = regexp.MustCompile(`(?m)^#{1,6}[ \t]+(.+?)[ \t]*#*$`)
	anchor   = regexp.MustCompile(`!?\[([^\]\n]+)\]\((https?://[^\s)]+)\)`)
	italic   = regexp.MustCompile(`(^|[^*\w])\*([^*\s](?:[^*\n]*[^*\s])?)\*($|[^*\w])`)
	bold     = regexp.MustCompile(`\*\*([^\s*](?:[^\n]*?[^\s])?)\*\*`)
	struck   = regexp.MustCompile(`~~([^\s~](?:[^\n]*?[^\s~])?)~~`)
)

// written changes the Markdown that people and agents write in Ahoy for the
// marks of WhatsApp, which has others. Code stays as it is.
func written(text string) string {
	var out strings.Builder
	at := 0
	for _, code := range codeSpan.FindAllStringIndex(text, -1) {
		out.WriteString(marks(text[at:code[0]]))
		out.WriteString(text[code[0]:code[1]])
		at = code[1]
	}
	out.WriteString(marks(text[at:]))
	return strings.TrimSpace(out.String())
}

func marks(text string) string {
	text = anchor.ReplaceAllStringFunc(text, func(all string) string {
		parts := anchor.FindStringSubmatch(all)
		if parts[1] == parts[2] {
			return parts[2]
		}
		return parts[1] + " (" + parts[2] + ")"
	})
	for range 2 { // two in a row share the space between them
		text = italic.ReplaceAllString(text, "${1}_${2}_${3}") // before bold leaves single ones
	}
	text = heading.ReplaceAllStringFunc(text, func(all string) string {
		return "**" + strings.ReplaceAll(heading.FindStringSubmatch(all)[1], "**", "") + "**"
	})
	text = bold.ReplaceAllString(text, "*$1*")
	return struck.ReplaceAllString(text, "~$1~")
}
