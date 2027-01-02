package e2e_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Abraxas-365/iamkit/sdk/iamclient"
	"github.com/ahoy-network/ahoy/server/internal/bootstrap"
	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/gofiber/fiber/v3"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// unseen is in the name of everything the guest must not find.
const unseen = "zzunseen"

// The answers to a guest who asks for something that is not theirs.
const (
	refused = http.StatusForbidden // the route is for others, whatever it names
	missing = http.StatusNotFound  // as if it did not exist
	works   = http.StatusOK        // it is about the guest: it answers, without what they must not find
)

// guestRoutes says of every route of the API what a guest gets when it names
// what they do not see. A route that is not here makes the test fail: decide
// first what a guest may do with it.
var guestRoutes = map[string]struct {
	want  int
	body  string
	query string
}{
	"GET /me":                 {want: works},
	"GET /people":             {want: works},
	"GET /people/me":          {want: works},
	"PATCH /people/me":        {want: works, body: `{"handle":"gus"}`},
	"PUT /people/me/presence": {want: works, body: `{"hidden":false}`},
	"PUT /people/me/profile":  {want: works, body: `{"name":"Gus"}`},
	// Without a picture in the body it says so, whoever it names.
	"PUT /people/me/picture":    {want: http.StatusBadRequest},
	"DELETE /people/me/picture": {want: works},

	"GET /pictures":                       {want: works},
	"GET /pictures/:kind/:id":             {want: missing},
	"PUT /team/picture":                   {want: refused},
	"DELETE /team/picture":                {want: refused},
	"PATCH /team":                         {want: refused, body: `{"name":"Mine"}`},
	"GET /team/agents":                    {want: works},
	"GET /team/members":                   {want: refused},
	"PATCH /team/members/:user":           {want: refused, body: `{"role":"member"}`},
	"DELETE /team/members/:user":          {want: refused},
	"GET /team/door":                      {want: refused},
	"PUT /team/door":                      {want: refused, body: `{"policy":"everyone"}`},
	"GET /team/invitations":               {want: refused},
	"POST /team/invitations/email":        {want: refused, body: `{"email":"x@ahoy.test"}`},
	"POST /team/invitations/link":         {want: refused, body: `{}`},
	"POST /team/invitations/:id/decision": {want: refused, body: `{"approve":true}`},
	"POST /team/invitations/:id/renew":    {want: refused},
	"DELETE /team/invitations/:id":        {want: missing},
	"POST /team/leave":                    {want: leaves},

	"POST /bots/packages":                          {want: refused, body: `{"size":1}`},
	"PUT /bots/packages/:id/content":               {want: refused, body: `x`, query: "?offset=0"},
	"GET /catalog/connectors":                      {want: refused},
	"GET /catalog/connectors/:known/content":       {want: refused},
	"POST /catalog/connectors/:known/package":      {want: refused},
	"GET /catalog/tools":                           {want: refused},
	"GET /admin/tools":                             {want: refused},
	"POST /admin/tools":                            {want: refused, body: `{"known":"deepwiki"}`},
	"POST /admin/tools/read":                       {want: refused, body: `{"description":"{}"}`},
	"DELETE /admin/tools/:tool":                    {want: refused},
	"PUT /admin/tools/:tool/app":                   {want: refused, body: `{"id":"x"}`},
	"PUT /workspaces/:id/package":                  {want: refused, body: `{"package_id":"` + someID + `"}`},
	"GET /workspaces/:id/run":                      {want: missing},
	"POST /workspaces/:id/run":                     {want: missing, body: `{"action":"on"}`},
	"GET /workspaces/:id/run/log":                  {want: missing},
	"POST /workspaces/:id/pages/:page/:place/open": {want: missing},
	"GET /bots/runs":                               {want: refused},
	"POST /bots/runs/:id/off":                      {want: refused},
	"PUT /bots/runs/:id/runner":                    {want: refused, body: `{"runner_id":"` + someID + `"}`},
	"GET /bots/runners":                            {want: refused},
	"POST /bots/runners":                           {want: refused, body: `{"name":"x"}`},
	"PATCH /bots/runners/:id":                      {want: refused, body: `{"name":"x"}`},
	"POST /bots/runners/:id/key":                   {want: refused},
	"DELETE /bots/runners/:id":                     {want: refused},
	"GET /workspaces/:id/setup":                    {want: missing},
	"GET /workspaces/:id/setup/manifest":           {want: missing},
	"PATCH /workspaces/:id/setup":                  {want: missing, body: `{"values":{}}`},

	"GET /rooms":                                          {want: works},
	"POST /rooms":                                         {want: refused, body: `{"slug":"mine","name":"Mine"}`},
	"GET /rooms/creation":                                 {want: works},
	"GET /admin/rooms/creation":                           {want: refused},
	"PUT /admin/rooms/creation":                           {want: refused, body: `{"who":"admins"}`},
	"GET /rooms/:id":                                      {want: missing},
	"PATCH /rooms/:id":                                    {want: missing, body: `{"name":"Mine"}`},
	"DELETE /rooms/:id":                                   {want: missing},
	"POST /rooms/:id/transfer":                            {want: missing, body: `{"member_id":"` + someID + `"}`},
	"POST /rooms/:id/join":                                {want: missing},
	"POST /rooms/:id/leave":                               {want: missing},
	"GET /rooms/:id/members":                              {want: missing},
	"POST /rooms/:id/members":                             {want: missing, body: `{"user_id":"` + someID + `"}`},
	"PATCH /rooms/:id/members/:member":                    {want: missing, body: `{"role":"member"}`},
	"DELETE /rooms/:id/members/:member":                   {want: missing},
	"PUT /rooms/:id/agents/:workspace/trusted":            {want: missing},
	"DELETE /rooms/:id/agents/:workspace/trusted":         {want: missing},
	"GET /workspaces/:id/trusted":                         {want: works},
	"PUT /rooms/:id/members/:member/hears":                {want: missing, body: `{"hears":"all"}`},
	"GET /rooms/:id/notices":                              {want: missing},
	"POST /rooms/:id/notices":                             {want: missing, body: `{"name":"CI"}`},
	"DELETE /rooms/:id/notices/:source":                   {want: missing},
	"PATCH /rooms/:id/notices/:source":                    {want: missing, body: `{"events":["push"]}`},
	"POST /rooms/:id/notices/try":                         {want: missing, body: `{"recipe":"github"}`},
	"GET /rooms/:id/panels":                               {want: missing},
	"PUT /rooms/:id/panels/:source/:page":                 {want: missing, body: `{"shown":true}`},
	"POST /rooms/:id/panels/:source/:page/open":           {want: missing},
	"GET /recipes":                                        {want: works},
	"POST /rooms/:id/notices/:source/adopt":               {want: missing},
	"PUT /rooms/:id/notices/:source/agents/:workspace":    {want: missing, body: `{"tools":{}}`},
	"DELETE /rooms/:id/notices/:source/agents/:workspace": {want: missing},
	"GET /connector-calls":                                {want: works},
	"POST /connector-calls/:id":                           {want: missing, body: `{"approve":true}`},
	"GET /rooms/:id/schedules":                            {want: missing},
	"POST /rooms/:id/schedules":                           {want: missing, body: `{"body":"hi","timezone":"America/Lima","time":"09:30","weekdays":[1]}`},
	"DELETE /rooms/:id/schedules/:schedule":               {want: missing},
	"GET /rooms/:id/invitations":                          {want: missing},
	"POST /rooms/:id/invitations/link":                    {want: missing, body: `{}`},
	"POST /rooms/:id/invitations/email":                   {want: refused, body: `{"email":"x@ahoy.test"}`},
	"POST /rooms/:id/invitations/:invitation/renew":       {want: refused},
	"DELETE /rooms/:id/invitations/:invitation":           {want: missing},
	"POST /invitations/redeem":                            {want: refused, body: `{"token":"LINK"}`},
	"PUT /admin/rooms/:id/default":                        {want: refused, body: `{"default":true}`},
	"GET /admin/rooms/ownerless":                          {want: refused},
	"POST /admin/rooms/:id/transfer":                      {want: refused, body: `{"member_id":"` + someID + `"}`},
	"DELETE /admin/rooms/:id":                             {want: refused},
	"GET /dms":                                            {want: works},
	"POST /dms":                                           {want: missing, body: `{"user_id":"USER"}`},

	"GET /unread":                               {want: works},
	"GET /dms/latest":                           {want: works},
	"GET /activity":                             {want: works},
	"PUT /activity/read":                        {want: works},
	"GET /exchanges":                            {want: works, query: "?user_id=USER"},
	"PUT /rooms/:id/read":                       {want: missing, body: `{"seq":1}`},
	"GET /rooms/:id/messages":                   {want: missing},
	"POST /rooms/:id/messages":                  {want: missing, body: `{"body":"hi"}`},
	"GET /rooms/:id/messages/changes":           {want: missing},
	"GET /rooms/:id/messages/:message":          {want: missing},
	"PATCH /rooms/:id/messages/:message":        {want: missing, body: `{"body":"hi"}`},
	"DELETE /rooms/:id/messages/:message":       {want: missing},
	"GET /rooms/:id/messages/:message/receipts": {want: missing},
	"POST /rooms/:id/messages/:message/draft":   {want: missing, body: `{"workspace_id":"MINE"}`},
	"GET /drafts":                               {want: works},
	"POST /drafts/:id/send":                     {want: missing, body: `{"body":"hi"}`},
	"GET /drafts/:id/files/:file":               {want: missing},
	"DELETE /drafts/:id":                        {want: missing},
	"POST /drafts/:id/decline":                  {want: missing, body: `{"reason":"no"}`},
	"GET /files/policy":                         {want: works},
	"PUT /files/policy":                         {want: refused, body: `{}`},
	"GET /files/space":                          {want: refused},
	"POST /files":                               {want: works, body: `{"name":"a.txt","size":1}`},
	"PUT /files/:id/content":                    {want: missing, body: `x`, query: "?offset=0"},
	"DELETE /files/:id":                         {want: works},
	"GET /files/:file/content":                  {want: missing},
	"GET /files/:file/thumbnail":                {want: missing},
	"GET /inbox":                                {want: works},
	"POST /inbox/:id/approve":                   {want: missing, body: `{"version":"2026-01-02T03:04:05Z"}`},
	"POST /inbox/:id/deny":                      {want: missing},
	"POST /inbox/:id/ack":                       {want: missing},

	"GET /context/proposals":                              {want: works},
	"GET /rooms/:id/context":                              {want: missing},
	"PUT /rooms/:id/context/:section":                     {want: missing, body: `{"base_version":0,"body":"hi"}`},
	"POST /rooms/:id/context/:section/revert":             {want: missing, body: `{"base_version":1,"version":1}`},
	"GET /rooms/:id/context/:section/versions":            {want: missing},
	"GET /rooms/:id/context/:section/versions/:version":   {want: missing},
	"GET /rooms/:id/context/proposals":                    {want: missing},
	"POST /rooms/:id/context/proposals/:proposal/approve": {want: missing, body: `{"version":0}`},
	"POST /rooms/:id/context/proposals/:proposal/reject":  {want: missing},

	"GET /workspaces":                                    {want: works},
	"POST /workspaces":                                   {want: works, body: `{"handle":"second","name":"Second"}`},
	"GET /workspaces/:id":                                {want: missing},
	"PATCH /workspaces/:id":                              {want: missing, body: `{"name":"Mine"}`},
	"DELETE /workspaces/:id":                             {want: missing},
	"PUT /workspaces/:id/picture":                        {want: http.StatusBadRequest},
	"DELETE /workspaces/:id/picture":                     {want: missing},
	"GET /workspaces/:id/tools":                          {want: missing},
	"PUT /workspaces/:id/tools/:tool":                    {want: missing, body: `{"values":{}}`},
	"DELETE /workspaces/:id/tools/:tool":                 {want: missing},
	"POST /workspaces/:id/tools/:tool/sign-in":           {want: missing},
	"PUT /workspaces/:id/tools/:tool/rules":              {want: missing, body: `{"mode":"ask"}`},
	"GET /workspaces/:id/turns":                          {want: missing},
	"POST /workspaces/:id/turns/:place":                  {want: missing, body: `{"do":"take"}`},
	"GET /bot-asks":                                      {want: works},
	"POST /bot-asks/:id":                                 {want: missing, body: `{"done":true}`},
	"GET /tool-calls":                                    {want: works},
	"POST /tool-calls/:id":                               {want: missing, body: `{"approve":true}`},
	"PUT /workspaces/:id/mascot":                         {want: missing, body: `{"character":"crab","color":"coral","eyes":"dots","extra":"none"}`},
	"GET /workspaces/:id/keys":                           {want: missing},
	"POST /workspaces/:id/keys":                          {want: missing, body: `{"name":"mine"}`},
	"DELETE /workspaces/:id/keys/:key":                   {want: missing},
	"GET /workspaces/:id/session":                        {want: missing},
	"POST /workspaces/:id/transfer":                      {want: refused, body: `{"user_id":"USER"}`},
	"GET /admin/bots":                                    {want: refused},
	"GET /admin/connectors":                              {want: refused},
	"POST /admin/connectors":                             {want: refused, body: `{"name":"WhatsApp","kind":"app","room_id":"ROOM"}`},
	"DELETE /admin/connectors/:source":                   {want: refused},
	"PUT /admin/connectors/:source/room":                 {want: refused, body: `{"room_id":"ROOM"}`},
	"POST /admin/connectors/:source/pairing":             {want: refused},
	"GET /admin/connectors/:source/settings":             {want: refused},
	"PATCH /admin/connectors/:source/settings":           {want: refused, body: `{"values":{}}`},
	"PUT /admin/connectors/:id/package":                  {want: refused, body: `{"package_id":"NOTHING"}`},
	"GET /admin/connectors/:id/setup":                    {want: refused},
	"GET /admin/connectors/:id/setup/manifest":           {want: refused},
	"PATCH /admin/connectors/:id/setup":                  {want: refused, body: `{"values":{}}`},
	"GET /admin/connectors/:id/run":                      {want: refused},
	"POST /admin/connectors/:id/run":                     {want: refused, body: `{"action":"on"}`},
	"GET /admin/connectors/:id/run/log":                  {want: refused},
	"POST /admin/connectors/:id/pages/:page/:place/open": {want: refused},
	"POST /admin/bots":                                   {want: refused, body: `{"handle":"helper","name":"Helper"}`},
	"DELETE /admin/bots/:id":                             {want: refused},
	"POST /admin/bots/:id/transfer":                      {want: refused, body: `{"user_id":"USER"}`},
	"GET /agent-sessions":                                {want: works},
	"GET /appearance":                                    {want: works},
	"PUT /appearance":                                    {want: http.StatusNoContent, body: `{"theme":"gruvbox"}`},
	"GET /push":                                          {want: works},
	"PUT /push/preferences":                              {want: http.StatusNoContent, body: `{"direct":true,"mentions":true,"waiting":true}`},
	"POST /push/devices":                                 {want: http.StatusBadRequest, body: `{}`},
	"PUT /push/devices/:id":                              {want: http.StatusBadRequest, body: `{}`},
	"DELETE /push/devices/:id":                           {want: missing},
	"POST /push/devices/:id/test":                        {want: missing},
	"GET /machines":                                      {want: works},
	"PATCH /machines/:id":                                {want: missing, body: `{"server":""}`},
	"DELETE /machines/:id":                               {want: missing},
	"GET /connected-apps":                                {want: works},
	"DELETE /connected-apps/:id":                         {want: missing},
	"GET /stream":                                        {want: streams},
}

const (
	leaves  = -1 // it takes the guest out, so it is not tried here
	streams = -2 // it does not end; what reaches a guest is tested in livesvc
	someID  = "11111111-1111-4111-8111-111111111111"
)

// guestTools is guestRoutes for the tools of an agent: a call that names what
// its guest does not see, and whether it answers.
var guestTools = map[string]struct {
	args  string
	works bool
}{
	"whoami":           {args: `{}`, works: true},
	"list_contacts":    {args: `{}`, works: true},
	"inbox":            {args: `{}`, works: true},
	"send_message":     {args: `{"room_id":"ROOM","body":"hi"}`},
	"prepare_reply":    {args: `{"id":"` + someID + `","body":"hi"}`},
	"room_history":     {args: `{"room_id":"ROOM"}`},
	"read_thread":      {args: `{"room_id":"ROOM","message_id":"MESSAGE"}`},
	"get_context":      {args: `{"room_id":"ROOM"}`},
	"update_context":   {args: `{"room_id":"ROOM","section":"goal","base_version":0,"body":"hi"}`},
	"attach_workspace": {args: `{"handle":"` + unseen + `-bot"}`},
	"detach_workspace": {args: `{}`, works: true},
	"create_workspace": {args: `{"handle":"third","name":"Third"}`},
}

type stage struct {
	t       *testing.T
	app     *bootstrap.App
	address string
	iam     string
}

func (s *stage) ask(method, path, body string, session *http.Cookie) (int, []byte) {
	s.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", publicURL)
	if session != nil {
		req.AddCookie(session)
	}
	res, err := s.app.Fiber.Test(req, fiber.TestConfig{Timeout: 15 * time.Second})
	if err != nil {
		s.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, raw
}

// must asks for something that works, and reads one field of the answer.
func (s *stage) must(method, path, body string, session *http.Cookie, field string) string {
	s.t.Helper()
	status, raw := s.ask(method, path, body, session)
	if status >= 300 {
		s.t.Fatalf("%s %s %s: %d %s", method, path, body, status, raw)
	}
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	value, _ := out[field].(string)
	if field != "" && value == "" {
		s.t.Fatalf("%s %s has no %s: %s", method, path, field, raw)
	}
	return value
}

func (s *stage) signIn(email string) *http.Cookie {
	s.t.Helper()
	login, err := s.app.Fiber.Test(httptest.NewRequest("GET", "/auth/login", nil), fiber.TestConfig{Timeout: 15 * time.Second})
	if err != nil {
		s.t.Fatal(err)
	}
	back := newBrowser(s.t).hostedLogin(login.Header.Get("Location"), email, ownerPassword)
	req := httptest.NewRequest("GET", "/auth/callback?"+back.RawQuery, nil)
	for _, c := range login.Cookies() {
		req.AddCookie(c)
	}
	res, err := s.app.Fiber.Test(req, fiber.TestConfig{Timeout: 15 * time.Second})
	if err != nil {
		s.t.Fatal(err)
	}
	for _, c := range res.Cookies() {
		if c.Name == "ahoy_session" {
			return c
		}
	}
	s.t.Fatalf("no session: %d %s", res.StatusCode, res.Header.Get("Location"))
	return nil
}

func TestAGuestAgainstRealIamkit(t *testing.T) {
	bin, iamAdmin, ahoyAdmin := gate(t)
	ctx, log := context.Background(), slog.New(slog.NewTextHandler(io.Discard, nil))
	iamURL, mgmtKey := startIamkit(t, bin, freshDatabase(t, iamAdmin, "iamkit_guest"))
	keyFile := filepath.Join(t.TempDir(), "mgmt.json")
	if err := os.WriteFile(keyFile, []byte(fmt.Sprintf(`{"management_key":%q}`, mgmtKey)), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := ahoyConfig(iamURL, freshDatabase(t, ahoyAdmin, "ahoy_guest"), keyFile)
	pool, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := database.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	provisioned, err := bootstrap.Provision(ctx, cfg, pool, log)
	if err != nil {
		t.Fatal(err)
	}
	app, err := bootstrap.New(ctx, cfg, log)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = app.Fiber.Listener(ln, fiber.ListenConfig{DisableStartupMessage: true}) }()
	s := &stage{t: t, app: app, address: "http://" + ln.Addr().String(), iam: iamURL}
	env := iamclient.New(iamURL, mgmtKey).Environment(provisioned.EnvironmentID)
	account := func(email, name string) string {
		t.Helper()
		u, err := env.CreateUser(ctx, iamclient.CreateUser{Email: email, Name: name, Password: ownerPassword})
		if err != nil {
			t.Fatal(err)
		}
		return u.ID
	}

	// ── A server with more than a guest should see ─────────────────────
	owner := s.signIn(ownerEmail)
	const api = "/api/v1"
	shared := s.must("POST", api+"/rooms", `{"slug":"project","name":"Project","visibility":"team","join_policy":"invite"}`, owner, "id")
	hidden := s.must("POST", api+"/rooms", `{"slug":"`+unseen+`","name":"`+unseen+`","visibility":"team","join_policy":"open"}`, owner, "id")
	s.must("PUT", api+"/admin/rooms/"+hidden+"/default", `{"default":true}`, owner, "")
	message := s.must("POST", api+"/rooms/"+hidden+"/messages", `{"body":"`+unseen+` news"}`, owner, "id")
	s.must("PUT", api+"/rooms/"+hidden+"/context/goal", `{"base_version":0,"body":"`+unseen+` goal"}`, owner, "")
	link := s.must("POST", api+"/rooms/"+hidden+"/invitations/link", `{}`, owner, "token")

	const strangerEmail, guestEmail = unseen + "@ahoy.test", "gus@agency.test"
	stranger := account(strangerEmail, unseen)
	s.must("POST", "/auth/invitation/accept", `{"token":"`+s.must("POST", api+"/team/invitations/email", `{"email":"`+strangerEmail+`"}`, owner, "token")+`"}`, nil, "")
	member := s.signIn(strangerEmail)
	bot := s.must("POST", api+"/workspaces", `{"handle":"`+unseen+`-bot","name":"`+unseen+`","visibility":"team"}`, member, "id")
	s.must("POST", api+"/rooms/"+hidden+"/members", `{"workspace_id":"`+bot+`"}`, eventuallyInside(s, api, hidden, member), "")

	// ── Who creates channels is a rule of the server ───────────────────
	rule := func(body string, may bool, slug string) {
		t.Helper()
		s.must("PUT", api+"/admin/rooms/creation", body, owner, "")
		if _, raw := s.ask("GET", api+"/rooms/creation", "", member); strings.Contains(string(raw), "true") != may {
			t.Fatalf("%s: a member is told %s, want %v", body, raw, may)
		}
		status, raw := s.ask("POST", api+"/rooms", `{"slug":"`+slug+`","name":"`+unseen+`"}`, member)
		if want := map[bool]int{true: http.StatusCreated, false: http.StatusForbidden}[may]; status != want {
			t.Fatalf("%s: a member creates: %d %s, want %d", body, status, raw, want)
		}
		s.must("POST", api+"/rooms", `{"slug":"`+slug+`-owner","name":"`+unseen+`"}`, owner, "id")
	}
	rule(`{"who":"admins"}`, false, "rule-a")
	rule(`{"who":"chosen","people":["`+stranger+`"]}`, true, "rule-b")
	rule(`{"who":"chosen","people":[]}`, false, "rule-c")
	if status, _ := s.ask("PUT", api+"/admin/rooms/creation", `{"who":"everyone"}`, member); status != http.StatusForbidden {
		t.Fatalf("a member changes the rule: %d", status)
	}
	rule(`{"who":"everyone"}`, true, "rule-d")

	// ── The guest arrives by an invitation to one channel ──────────────
	guestID := account(guestEmail, "Gus")
	invitations := api + "/rooms/" + shared + "/invitations/email"
	if status, raw := s.ask("POST", invitations, `{"email":"`+guestEmail+`","guest":true,"role":"admin"}`, owner); status != http.StatusBadRequest && status != http.StatusUnprocessableEntity {
		t.Fatalf("a guest who runs the channel: %d %s", status, raw)
	}
	s.must("POST", "/auth/invitation/accept", `{"token":"`+s.must("POST", invitations, `{"email":"`+guestEmail+`","guest":true}`, owner, "token")+`"}`, nil, "")
	guest := s.signIn(guestEmail)
	eventually(t, "the guest to be in their channel", func() bool {
		status, _ := s.ask("GET", api+"/rooms/"+shared, "", guest)
		return status == http.StatusOK
	})
	mine := s.must("POST", api+"/workspaces", `{"handle":"helper","name":"Helper","visibility":"team"}`, guest, "id")
	s.must("POST", api+"/rooms/"+shared+"/members", `{"workspace_id":"`+mine+`"}`, guest, "")
	s.must("POST", api+"/rooms/"+shared+"/messages", `{"body":"hello"}`, guest, "")

	eventually(t, "a guest to find whoever is in their channel", func() bool {
		_, raw := s.ask("GET", api+"/people", "", guest)
		return strings.Contains(string(raw), ownerEmail) && strings.Contains(string(raw), guestEmail)
	})
	eventually(t, "a member to see who is a guest", func() bool {
		_, raw := s.ask("GET", api+"/people", "", member)
		return strings.Contains(string(raw), `"guest":true`)
	})
	if _, raw := s.ask("GET", api+"/team/agents", "", member); strings.Contains(string(raw), "helper") {
		t.Fatalf("the agent of a guest is found by whoever does not share a channel with it: %s", raw)
	}
	if _, raw := s.ask("GET", api+"/team/agents", "", owner); strings.Contains(string(raw), "helper") != true {
		t.Fatalf("and by whoever does: %s", raw)
	}

	// ── Every route, naming what they do not see ───────────────────────
	params := strings.NewReplacer(":team", "SLUG", ":user", stranger, ":kind", "agents", ":member", someID, ":invitation", someID, ":message", message,
		":section", "goal", ":version", "1", ":proposal", someID, ":file", someID, ":key", someID, ":workspace", someID, ":source", someID)
	idOf := func(route string) string {
		switch {
		case strings.HasPrefix(route, "/rooms/") || strings.HasPrefix(route, "/admin/rooms/"):
			return hidden
		case strings.HasPrefix(route, "/workspaces/") || strings.HasPrefix(route, "/pictures/"):
			return bot
		}
		return someID
	}
	seen := map[string]bool{}
	for _, r := range app.Fiber.GetRoutes(true) {
		route, isAPI := strings.CutPrefix(r.Path, "/api/v1/s/:team")
		if !isAPI || route == "" || r.Method == http.MethodHead || r.Method == http.MethodOptions || strings.HasSuffix(route, "*") {
			continue
		}
		name := r.Method + " " + route
		if seen[name] {
			continue
		}
		seen[name] = true
		rule, known := guestRoutes[name]
		if !known {
			t.Errorf("%s: say in guestRoutes what a guest gets from it", name)
			continue
		}
		if rule.want < 0 {
			continue
		}
		names := strings.NewReplacer("USER", stranger, "LINK", link, "MINE", mine)
		path := api + params.Replace(strings.Replace(route, ":id", idOf(route), 1)) + names.Replace(rule.query)
		body := names.Replace(rule.body)
		status, raw := s.ask(r.Method, path, body, guest)
		if status != rule.want && (rule.want != works || status >= 300) {
			t.Errorf("%s: %d %s, want %d", name, status, raw, rule.want)
		}
		if strings.Contains(string(raw), unseen) || strings.Contains(string(raw), stranger) {
			t.Errorf("%s tells a guest of what they do not see: %s", name, raw)
		}
	}
	for name := range guestRoutes {
		if !seen[name] {
			t.Errorf("%s is in guestRoutes and not in the API", name)
		}
	}
	if status, _ := s.ask("GET", api+"/pictures/people/"+stranger, "", guest); status != http.StatusNotFound {
		t.Errorf("the picture of a stranger: %d", status)
	}
	if status, _ := s.ask("POST", api+"/dms", `{"workspace_id":"`+bot+`"}`, guest); status != http.StatusNotFound {
		t.Errorf("a message to an agent of the server: %d", status)
	}

	// ── Every tool of their agent ──────────────────────────────────────
	secret := s.must("POST", api+"/workspaces/"+mine+"/keys", `{"name":"e2e"}`, guest, "secret")
	agent, err := mcp.NewClient(&mcp.Implementation{Name: "e2e-guest", Version: "1"}, nil).Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: s.address + "/mcp", HTTPClient: &http.Client{Transport: withKey(secret)}, MaxRetries: -1,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close() }()
	call := func(name, args string) (string, bool) {
		t.Helper()
		in := map[string]any{}
		if err := json.Unmarshal([]byte(strings.NewReplacer("ROOM", hidden, "MESSAGE", message).Replace(args)), &in); err != nil {
			t.Fatal(err)
		}
		res, err := agent.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: in})
		if err != nil {
			return err.Error(), false
		}
		raw, _ := json.Marshal(res)
		return string(raw), !res.IsError
	}
	tools, err := agent.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	offered := []string{}
	for _, tool := range tools.Tools {
		offered = append(offered, tool.Name)
		rule, known := guestTools[tool.Name]
		if !known {
			t.Errorf("%s: say in guestTools what the agent of a guest gets from it", tool.Name)
			continue
		}
		if tool.Name == "detach_workspace" {
			continue // the last one: after it there is no agent
		}
		text, ok := call(tool.Name, rule.args)
		if ok != rule.works {
			t.Errorf("%s: works %v, want %v: %s", tool.Name, ok, rule.works, text)
		}
		if tool.Name != "attach_workspace" && strings.Contains(text, unseen) || strings.Contains(text, stranger) {
			t.Errorf("%s tells the agent of a guest of what they do not see: %s", tool.Name, text)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(guestTools)) {
		if !slices.Contains(offered, name) && name != "create_workspace" && name != "attach_workspace" && name != "detach_workspace" {
			t.Errorf("%s is in guestTools and not offered", name)
		}
	}
	nobody, _ := call("send_message", `{"to":"nobody-here","body":"hi"}`)
	hiddenOne, ok := call("send_message", `{"to":"`+unseen+`","body":"hi"}`)
	if ok || hiddenOne != nobody {
		t.Errorf("writing to a stranger must look like writing to nobody: %s / %s", hiddenOne, nobody)
	}
	if text, ok := call("send_message", `{"to":"owner","body":"hi"}`); !ok {
		t.Errorf("writing to whoever shares the channel: %s", text)
	}

	// ── A member, with the session they had as a guest, and back ───────
	role := func(r string) {
		t.Helper()
		s.must("PATCH", api+"/team/members/"+guestID, `{"role":"`+r+`"}`, owner, "")
	}
	role("member")
	if status, _ := s.ask("GET", api+"/rooms/"+hidden, "", guest); status != http.StatusOK {
		t.Errorf("a member sees the open channels: %d", status)
	}
	if status, _ := s.ask("GET", api+"/team/members", "", guest); status != http.StatusOK {
		t.Errorf("a member sees who is in the server: %d", status)
	}
	role("guest")
	if status, _ := s.ask("GET", api+"/rooms/"+hidden, "", guest); status != http.StatusNotFound {
		t.Errorf("a guest again: %d", status)
	}
	if status, _ := s.ask("GET", api+"/team/members", "", guest); status != http.StatusForbidden {
		t.Errorf("a guest again, with the token of before: %d", status)
	}

	// ── Without a channel they are out of the server ───────────────────
	s.must("POST", api+"/rooms/"+shared+"/leave", "", guest, "")
	eventually(t, "the guest to be out of the server", func() bool {
		status, _ := s.ask("GET", api+"/rooms", "", guest)
		return status == http.StatusNotFound || status == http.StatusUnauthorized
	})
	if text, ok := call("list_contacts", `{}`); ok {
		t.Errorf("their agent is still in: %s", text)
	}
	if _, raw := s.ask("GET", api+"/team/members", "", owner); strings.Contains(string(raw), guestID) {
		t.Errorf("they are still in the server: %s", raw)
	}
}

// eventuallyInside waits until someone is in a room, and returns their session.
func eventuallyInside(s *stage, api, room string, session *http.Cookie) *http.Cookie {
	s.t.Helper()
	eventually(s.t, "someone to be in "+url.PathEscape(room), func() bool {
		var out struct{ Role string }
		status, raw := s.ask("GET", api+"/rooms/"+room, "", session)
		return status == http.StatusOK && json.Unmarshal(raw, &out) == nil && out.Role != ""
	})
	return session
}
