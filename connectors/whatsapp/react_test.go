package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"
)

var meHidden = types.NewJID("987654321098765", types.HiddenUserServer)

func around(body string, c *waE2E.ContextInfo) *waE2E.Message {
	return &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: &body, ContextInfo: c}}
}

func TestInAGroupTheAgentHearsWhatIsSaidToIt(t *testing.T) {
	said := map[string]*waE2E.Message{
		"plain":           text("see you at 8"),
		"tags another":    around("@Leo", &waE2E.ContextInfo{MentionedJID: []string{"51911111111@s.whatsapp.net"}}),
		"answers another": around("yes", &waE2E.ContextInfo{StanzaID: proto.String("a"), Participant: proto.String("51911111111@s.whatsapp.net"), QuotedMessage: text("8?")}),
		"tags it":         around("@Shop", &waE2E.ContextInfo{MentionedJID: []string{"51911111111@s.whatsapp.net", me.String()}}),
		"tags it hidden":  around("@Shop", &waE2E.ContextInfo{MentionedJID: []string{meHidden.String()}}),
		"answers it":      around("thanks", &waE2E.ContextInfo{StanzaID: proto.String("a"), Participant: proto.String("51900000001:3@s.whatsapp.net"), QuotedMessage: text("open")}),
	}
	for name, m := range said {
		w := newWorld(t, "groups, direct")
		w.arrive(from(group, ana, "1", m), from(ana, ana, "2", text("hello")))
		got := w.deliver()
		if len(got) != 2 {
			t.Fatalf("%s: everything is shown: %+v", name, got)
		}
		for _, x := range got {
			if want := x.Thread == group.String() && !strings.Contains(name, " it"); x.Quiet != want {
				t.Errorf("%s in %s: quiet is %v", name, x.Thread, x.Quiet)
			}
		}
	}
	w := newWorld(t, "groups")
	w.ok(w.b.adopt(t.Context(), settings{Values: map[string]string{settingGroups: "true", settingHears: hearsAll}}))
	w.arrive(from(group, ana, "1", text("see you at 8")))
	if got := w.deliver(); len(got) != 1 || got[0].Quiet {
		t.Errorf("every message was asked for: %+v", got)
	}
}

func (w *world) ask(id, message, arguments string) string {
	w.t.Helper()
	c := call{ID: id, Tool: reactTool, Arguments: json.RawMessage(arguments)}
	c.Caller.Message = message
	w.ok(w.b.do(w.t.Context(), w.phone, c))
	return w.ahoy.settled[id]
}

func TestAnAgentReacts(t *testing.T) {
	w := newWorld(t, "groups, direct")
	edited := &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{Type: waE2E.ProtocolMessage_MESSAGE_EDIT.Enum(), EditedMessage: text("at 9")}}
	edited.ProtocolMessage.Key = &waCommon.MessageKey{ID: proto.String("G")}
	w.arrive(from(ana, ana, "D", text("hello")), from(group, ana, "E", edited))
	ids := map[string]string{}
	for _, m := range w.deliver() {
		ids[m.Thread] = "in-ahoy-" + m.ID
	}
	if got := w.ask("1", ids["51999888777"], `{"emoji":"❤️"}`); got != "done" {
		t.Fatal(got)
	}
	if got := w.ask("2", ids[group.String()], `{"emoji":""}`); got != "done" {
		t.Fatal(got)
	}
	direct, inGroup := w.phone.sent[0].m.GetReactionMessage(), w.phone.sent[1].m.GetReactionMessage()
	if w.phone.sent[0].to != ana || direct.GetText() != "❤️" || direct.GetKey().GetID() != "D" || direct.GetKey().GetFromMe() || direct.GetKey().Participant != nil {
		t.Errorf("got %v", direct)
	}
	if w.phone.sent[1].to != group || inGroup.GetText() != "" || inGroup.GetKey().GetID() != "G" || inGroup.GetKey().GetParticipant() != ana.String() {
		t.Errorf("the one that was edited: %v", inGroup)
	}

	w.phone.sends = []error{errors.New("cut")}
	if got := w.ask("cut", ids["51999888777"], `{"emoji":"👍"}`); got != "failed WhatsApp did not take it" {
		t.Errorf("cut: %q", got)
	}
	for id, x := range map[string][3]string{
		"text":    {ids["51999888777"], `{"emoji":"ok"}`, "one emoji"},
		"none":    {ids["51999888777"], `{}`, "which one"},
		"nowhere": {"", `{"emoji":"👍"}`, "no message"},
	} {
		if got := w.ask(id, x[0], x[1]); !strings.HasPrefix(got, "failed") || !strings.Contains(got, x[2]) {
			t.Errorf("%s: %q", id, got)
		}
	}
	if len(w.phone.sent) != 2 {
		t.Errorf("something else was sent: %+v", w.phone.sent[2:])
	}
}

func TestWhatIsAnEmoji(t *testing.T) {
	for text, want := range map[string]bool{"": true, "👍": true, "👍🏽": true, "❤️": true, "1️⃣": true, "👨‍👩‍👧‍👦": true, "🇵🇪": true, "ok": false, "👍 yes": false, "!": false, "7": false} {
		if isEmoji(text) != want {
			t.Errorf("%q: want %v", text, want)
		}
	}
}
