package noticehttp_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/notice/adapters/noticehttp"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// GitHub sends it as a form or as JSON, and signs what it sends as it is.
func TestGitHubPostsToAnAddress(t *testing.T) {
	r := newRig(t)
	r.app.Post(httpx.Hooks+":secret", noticehttp.New(r.svc, r.svc, r.svc, r.svc, "https://ahoy.test", 0).Receive)
	made, err := r.svc.Create(t.Context(), r.tenant, r.ann, r.sales.ID, notice.Create{Name: "GitHub", Recipe: notice.Written{Known: "github"}})
	r.ok(err)
	raw, err := os.ReadFile("../../testdata/github/pull_request.opened.json")
	r.ok(err)
	post := func(want int, key, kind, body string) {
		t.Helper()
		mac := hmac.New(sha256.New, []byte(key))
		mac.Write([]byte(body))
		req := httptest.NewRequest(http.MethodPost, httpx.Hooks+made.Secret, strings.NewReader(body))
		req.Header.Set("Content-Type", kind)
		req.Header.Set("X-GitHub-Event", "pull_request")
		req.Header.Set("X-GitHub-Delivery", kind)
		req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
		res, err := r.app.Test(req)
		r.ok(err)
		said, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if res.StatusCode != want {
			t.Errorf("%s: %d %s", kind, res.StatusCode, said)
		}
	}
	post(200, made.SignKey, "application/json", string(raw))
	form := "payload=" + strings.NewReplacer("%", "%25", "&", "%26", "+", "%2B", "\n", "%0A", " ", "+", "#", "%23").Replace(string(raw))
	post(200, made.SignKey, "application/x-www-form-urlencoded", form)
	post(401, "another", "application/json", string(raw))
	page, err := r.messages.List(t.Context(), r.tenant, room.Participant{User: r.ann}, r.sales.ID, message.Range{})
	r.ok(err)
	if len(page.Items) != 1 || page.Items[0].Replies != 1 || !strings.Contains(page.Items[0].Body, "asks to merge `changes` into `master`") {
		t.Errorf("got %+v", page.Items)
	}
}
