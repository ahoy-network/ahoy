package noticehttp_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/file/adapters/filemem"
	"github.com/ahoy-network/ahoy/server/internal/file/filesvc"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/message/adapters/messagemem"
	"github.com/ahoy-network/ahoy/server/internal/message/messagesvc"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/notice/adapters/noticehttp"
	"github.com/ahoy-network/ahoy/server/internal/notice/adapters/noticemem"
	"github.com/ahoy-network/ahoy/server/internal/notice/noticesvc"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/person"
	"github.com/ahoy-network/ahoy/server/internal/person/adapters/personmem"
	"github.com/ahoy-network/ahoy/server/internal/person/personsvc"
	"github.com/ahoy-network/ahoy/server/internal/platform/adapters/platformoss"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/room/adapters/roommem"
	"github.com/ahoy-network/ahoy/server/internal/room/roomsvc"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/team/adapters/teamfake"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/ahoy-network/ahoy/server/internal/workspace/adapters/workspacemem"
	"github.com/ahoy-network/ahoy/server/internal/workspace/workspacesvc"
	"github.com/gofiber/fiber/v3"
)

type everyone struct{ team.Places }

func (everyone) Recent(context.Context, identity.TenantID, identity.UserID) (team.Standing, error) {
	return team.Standing{Active: true, Permissions: []permission.Permission{permission.MessageSend}}, nil
}

// outside is a program that only knows the address, its key, HTTP and JSON.
type outside struct {
	t   *testing.T
	app *fiber.App
	key string
}

func (o outside) do(method, path, body string) (*http.Response, string) {
	o.t.Helper()
	req := httptest.NewRequest(method, "/connect/v1"+path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+o.key)
	res, err := o.app.Test(req, fiber.TestConfig{Timeout: 10 * time.Second})
	if err != nil {
		o.t.Fatal(err)
	}
	raw, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	return res, string(raw)
}

func (o outside) want(status int, method, path, body string) map[string]any {
	o.t.Helper()
	res, raw := o.do(method, path, body)
	if res.StatusCode != status {
		o.t.Fatalf("%s %s %s: %d %s", method, path, body, res.StatusCode, raw)
	}
	out := map[string]any{}
	_ = json.Unmarshal([]byte(raw), &out)
	return out
}

type rig struct {
	t        *testing.T
	app      *fiber.App
	tenant   identity.TenantID
	ann      identity.UserID
	sales    room.View
	bot      workspace.Workspace
	messages *messagesvc.Service
	svc      *noticesvc.Service
	rooms    *roomsvc.Service
}

func (r rig) ok(err error) {
	r.t.Helper()
	if err != nil {
		r.t.Fatal(err)
	}
}

func (r rig) connect(name string) (outside, notice.Source) {
	r.t.Helper()
	made, err := r.svc.Create(r.t.Context(), r.tenant, r.ann, r.sales.ID, notice.Create{Name: name, Kind: notice.KindApp})
	r.ok(err)
	return outside{r.t, r.app, made.Secret}, made.Source
}

// answer sends something to who is outside, as a person of the team.
func (r rig) answer(thread identity.MessageID, text string) message.Message {
	r.t.Helper()
	m, err := r.messages.Post(r.t.Context(), r.tenant, room.Participant{User: r.ann}, r.sales.ID, message.Post{Body: text, Thread: thread, ToOutside: true})
	r.ok(err)
	r.ok(r.svc.Queue(r.t.Context(), r.tenant, m.ID))
	return m.Message
}

func newRig(t *testing.T) rig {
	ctx, tenant, ann := t.Context(), identity.NewTenantID(), identity.NewUserID()
	r := rig{t: t, tenant: tenant, ann: ann}
	ok := r.ok
	quiet, plans := &eventtest.Recorder{}, platformoss.UnlimitedPlans{}
	people := personmem.New()
	_, err := people.Create(ctx, person.Person{Tenant: tenant, User: ann, Handle: "ann", Profile: person.Profile{Name: "Ann"}})
	ok(err)
	workspaces := workspacesvc.New(workspacemem.New(), plans, txn.Inline{}, quiet)
	rooms := roomsvc.New(roomsvc.Deps{
		Guests: teamfake.Guests{}, Repository: roommem.New(), People: personsvc.New(people, txn.Inline{}, quiet), Workspaces: workspaces, Plans: plans, Tx: txn.Inline{}, Events: quiet,
	})
	sales, err := rooms.Create(ctx, tenant, ann, room.Settings{Slug: "sales", Name: "Sales"})
	ok(err)
	bot, err := workspaces.Create(ctx, tenant, ann, workspace.Create{Handle: "robot", Name: "Robot", Bot: true})
	ok(err)
	_, err = rooms.AddAgent(ctx, tenant, ann, sales.ID, room.AddAgent{Workspace: bot.ID})
	ok(err)
	files := filesvc.New(filemem.New(), filemem.NewStorage(), txn.Inline{}, quiet)
	messages := messagesvc.New(messagesvc.Deps{Repository: messagemem.New(), Rooms: rooms, Files: files, Sending: files, Tx: txn.Inline{}, Events: quiet})
	svc := noticesvc.New(noticesvc.Deps{
		Repository: noticemem.New(), Rooms: rooms, Messages: messages, Said: messages, Files: files, Places: everyone{}, Tx: txn.Inline{}, Events: quiet,
	})
	app := fiber.New(fiber.Config{ErrorHandler: httpx.ErrorHandler(slog.New(slog.DiscardHandler))})
	noticehttp.New(svc, svc, svc, svc, "https://ahoy.test", 50*time.Millisecond).RegisterConnect(app.Group("/connect/v1"))
	r.app, r.sales, r.bot, r.messages, r.svc, r.rooms = app, sales, bot, messages, svc, rooms
	return r
}

func TestTheContractOfConnectors(t *testing.T) {
	r, ctx := newRig(t), t.Context()
	ok, app, tenant, ann, sales, bot, messages, svc := r.ok, r.app, r.tenant, r.ann, r.sales, r.bot, r.messages, r.svc
	chat, chatSource := r.connect("Chat")
	shop, shopSource := r.connect("Shop")

	if got := chat.want(200, "GET", "", ""); got["name"] != "Chat" {
		t.Fatalf("hello: %v", got)
	}
	outside{t, app, "ahc_nonsense"}.want(401, "GET", "", "")

	// 1. Notices. 2. Conversations.
	first := chat.want(200, "POST", "/messages", `{"id":"1","text":"the backup is done"}`)
	if again := chat.want(200, "POST", "/messages", `{"id":"1","text":"the backup is done"}`); again["id"] != first["id"] {
		t.Errorf("it was posted twice")
	}
	said := chat.want(200, "POST", "/messages", `{"id":"2","thread":"519","title":"Ana Pérez","from":{"id":"519","name":"Ana"},"text":"cancel mine"}`)
	chat.want(200, "POST", "/messages", `{"id":"3","thread":"519","team":true,"from":{"id":"600","name":"Luis"},"text":"one moment"}`)
	for body, names := range map[string]string{
		`{"text":"x"}`: "id",
		`{"id":"9","text":"x","from":{"name":"Ana"}}`: "from",
		`{"id":"9","text":"x","from":{"id":"519"}}`:   "from",
		`{"id":"9","text":"x","from":{}}`:             "from",
		`{"id":"9","text":"x","at":"now"}`:            `\"at\"`,
		`{"id":"9","thread":"519"}`:                   "message",
		`{"id":9,"text":"x"}`:                         "id cannot be a number",
		`{"id":"9","text":"x","from":{"id":519}}`:     "from.id cannot be a number",
		`{"id":`: "JSON",
	} {
		if res, raw := chat.do("POST", "/messages", body); res.StatusCode != 400 || !strings.Contains(raw, names) {
			t.Errorf("%s: %d %s", body, res.StatusCode, raw)
		}
	}
	quiet := chat.want(200, "POST", "/messages", `{"id":"q","thread":"519","quiet":true,"from":{"id":"700","name":"Leo"},"text":"between us"}`)
	if id, err := identity.ParseMessageID(quiet["id"].(string)); err != nil {
		t.Error(err)
	} else if got, err := messages.GetMany(ctx, tenant, []identity.MessageID{id}); err != nil || len(got) != 1 || !got[0].Quiet || got[0].GoesOn() {
		t.Errorf("quiet: %+v %v", got, err)
	}
	photo := chat.want(201, "POST", "/files", `{"name":"shoe.txt","size":5}`)
	if got := chat.want(200, "PUT", "/files/"+photo["id"].(string)+"?offset=0", "shoes"); got["ready"] != true {
		t.Fatalf("file: %v", got)
	}
	chat.want(200, "POST", "/messages", `{"id":"4","thread":"519","from":{"id":"519","name":"Ana"},"files":["`+photo["id"].(string)+`"]}`)

	// 3. Answers.
	ana, err := identity.ParseMessageID(said["id"].(string))
	ok(err)
	answer := r.answer(ana, "done")
	if _, raw := chat.do("GET", "/outbox", ""); raw != `{"items":[{"id":"`+answer.ID.String()+`","thread":"519","text":"done","files":[],"by":{"name":"Ann"}}],"calls":[]}` {
		t.Errorf("outbox: %s", raw)
	}
	chat.want(400, "POST", "/outbox/"+answer.ID.String(), `{"state":"sent","external_id":"x"}`)
	chat.want(400, "POST", "/outbox/"+answer.ID.String(), `{"state":"failed"}`)
	chat.want(204, "POST", "/outbox/"+answer.ID.String(), `{"state":"sent"}`)
	chat.want(204, "POST", "/outbox/"+answer.ID.String(), `{"state":"sent"}`)
	chat.want(409, "POST", "/outbox/"+answer.ID.String(), `{"state":"failed","error":"x"}`)
	chat.want(404, "POST", "/outbox/"+identity.NewMessageID().String(), `{"state":"sent"}`)
	shop.want(404, "POST", "/outbox/"+answer.ID.String(), `{"state":"sent"}`)
	if _, raw := chat.do("GET", "/outbox", ""); raw != `{"items":[],"calls":[]}` {
		t.Errorf("nothing is left: %s", raw)
	}

	// 4. Tools.
	shop.want(204, "PUT", "/tools", `{"tools":[{"name":"cancel_mine","description":"Cancel theirs","input":{},"for":"customer"},{"name":"list_all","description":"All of them"}]}`)
	for _, body := range []string{
		`{}`, `{"tools":null}`,
		`{"tools":[{"name":"reply","description":"x"}]}`, `{"tools":[{"name":"Cancel it","description":"x"}]}`, `{"tools":[{"name":"x"}]}`,
		`{"tools":[{"name":"x","description":"x","for":"everyone"}]}`, `{"tools":[{"name":"x","description":"x","input":{"type":"string"}}]}`,
		`{"tools":[{"name":"x","description":"x"},{"name":"x","description":"y"}]}`, `{"tools":[{"name":"x","description":"x","scope":"all"}]}`,
	} {
		shop.want(400, "PUT", "/tools", body)
	}
	robot := room.Participant{User: ann, Workspace: bot.ID}
	ok(svc.LinkAgent(ctx, tenant, ann, sales.ID, shopSource.ID, bot.ID, notice.Grants{"cancel_mine": notice.GrantFree, "list_all": notice.GrantFree}))
	if got, err := svc.Offered(ctx, tenant, robot, []identity.MessageID{ana}, false); err != nil || len(got) != 1 || got[0].Name != "shop_cancel_mine" {
		t.Fatalf("without for, a tool is of the team: %+v %v", got, err)
	}
	use := func(name, key string, messages ...identity.MessageID) <-chan notice.Used {
		out := make(chan notice.Used, 1)
		go func() {
			used, err := svc.UseTool(ctx, tenant, robot, notice.Ask{Name: name, ClientKey: key, Messages: messages, Arguments: json.RawMessage(`{"hour":"20:00"}`)})
			if err != nil {
				t.Error(err)
			}
			out <- used
		}()
		return out
	}
	next := func() (map[string]any, string) {
		t.Helper()
		for range 100 {
			_, raw := shop.do("GET", "/outbox", "")
			var got struct{ Calls []json.RawMessage }
			ok(json.Unmarshal([]byte(raw), &got))
			if len(got.Calls) > 0 {
				call := map[string]any{}
				ok(json.Unmarshal(got.Calls[0], &call))
				return call, string(got.Calls[0])
			}
		}
		t.Fatal("no call came")
		return nil, ""
	}
	shop.want(200, "GET", "/outbox", "") // it is connected
	used := use("shop_cancel_mine", "a", ana)
	call, raw := next()
	id := call["id"].(string)
	want := `{"id":"` + id + `","tool":"cancel_mine","arguments":{"hour":"20:00"},"caller":{"agent":"robot","from":{"via":"` + chatSource.ID.String() + `","id":"519","name":"Ana"}}}`
	if raw != want {
		t.Errorf("call:\n%s\n%s", raw, want)
	}
	shop.want(400, "POST", "/calls/"+id, `{"state":"failed"}`)
	shop.want(400, "POST", "/calls/"+id, `{"state":"sent"}`)
	shop.want(400, "POST", "/calls/"+id, `{"state":"done","error":"no"}`)
	chat.want(404, "POST", "/calls/"+id, `{"state":"done"}`)
	shop.want(204, "POST", "/calls/"+id, `{"state":"done","result":"cancelled"}`)
	shop.want(204, "POST", "/calls/"+id, `{"state":"done","result":"cancelled"}`)
	if got := <-used; got.Call.State != notice.CallDone || got.Call.Result != "cancelled" {
		t.Errorf("got %+v", got.Call)
	}
	shop.want(409, "POST", "/calls/"+id, `{"state":"failed","error":"no"}`)

	team, err := messages.Post(ctx, tenant, room.Participant{User: ann}, sales.ID, message.Post{Body: "what is there?"})
	ok(err)
	used = use("shop_list_all", "b", team.ID)
	call, raw = next()
	if strings.Contains(raw, `"from"`) || strings.Contains(raw, `"thread"`) {
		t.Errorf("nobody is outside: %s", raw)
	}
	shop.want(204, "POST", "/calls/"+call["id"].(string), `{"state":"failed","error":"closed"}`)
	if got := <-used; got.Call.State != notice.CallFailed || got.Call.Result != "closed" {
		t.Errorf("got %+v", got.Call)
	}
}

func TestAConnectorIsLinkedToItsAccount(t *testing.T) {
	r := newRig(t)
	app, source := r.connect("WhatsApp")
	if got := app.want(200, "PUT", "/pairing", `{"state":"needed"}`); got["wanted"] != false {
		t.Fatalf("got %v", got)
	}
	if got := app.want(200, "GET", "/pairing", ""); got["wanted"] != false {
		t.Fatalf("got %v", got)
	}
	_, err := r.svc.WantPairing(t.Context(), r.tenant, r.ann, source.ID)
	r.ok(err)
	if got := app.want(200, "GET", "/pairing", ""); got["wanted"] != true {
		t.Fatalf("got %v", got)
	}
	app.want(200, "PUT", "/pairing", `{"state":"code","code":"2@abc","seconds":20,"how":"Linked devices"}`)
	app.want(200, "PUT", "/pairing", `{"state":"done","account":"+51 999"}`)
	for _, bad := range []string{`{}`, `{"state":"code","code":"a"}`, `{"state":"code","code":"a","seconds":601}`, `{"state":"code","code":"a","seconds":-1}`, `{"state":"needed","qr":"a"}`} {
		app.want(400, "PUT", "/pairing", bad)
	}
}
