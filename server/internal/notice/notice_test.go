package notice_test

import (
	"strings"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/notice"
)

func TestWhatANoticeSays(t *testing.T) {
	many := strings.Repeat("ñ", message.MaxBodyLen)
	long := strings.Repeat("ñ", message.MaxBodyLen+5)
	for name, tc := range map[string]struct{ body, want string }{
		"the text of Slack's JSON": {`{"text": " down ", "channel": "#x"}`, "down"},
		"other JSON":               {`{"level":"error"}`, "```json\n{\n  \"level\": \"error\"\n}\n```"},
		"a text that is not one":   {`{"text":{"a":1}}`, "```json\n{\n  \"text\": {\n    \"a\": 1\n  }\n}\n```"},
		"plain text":               {"disk full\n", "disk full"},
		"with nulls":               {"a\x00b", "ab"},
		"nothing":                  {" ", ""},
		"not text":                 {"\xff\xfe", ""},
		"too long as JSON":         {`"` + many + `"`, "```json\n\"" + many[:2*(message.MaxBodyLen-14)] + "…\n```"},
		"too long":                 {long, strings.Repeat("ñ", message.MaxBodyLen-1) + "…"},
	} {
		in := notice.Send{Body: []byte(tc.body)}
		if got := in.Text(); got != tc.want {
			t.Errorf("%s: got %.80q, want %.80q", name, got, tc.want)
		}
		if err := in.Validate(); (err == nil) != (tc.want != "") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestSecrets(t *testing.T) {
	tenant := identity.NewTenantID()
	secret, err := notice.NewSecret(notice.KindHook, tenant)
	if err != nil {
		t.Fatal(err)
	}
	if got, hash, err := notice.ParseSecret(notice.KindHook, secret); err != nil || got != tenant || string(hash) != string(notice.HashOf(secret)) {
		t.Fatalf("got %v %v", got, err)
	}
	for _, bad := range []string{"", "ahn_", secret[4:], secret[:len(secret)-1], "ahn_x_" + secret[41:], "ahk_" + secret[4:]} {
		if _, _, err := notice.ParseSecret(notice.KindHook, bad); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
}
