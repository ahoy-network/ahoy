package noticehttp_test

import (
	"bufio"
	"encoding/json"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/gofiber/fiber/v3"
)

type program struct {
	t     *testing.T
	in    io.Writer
	lines chan string
}

// run starts a connector of the repository, which is what people copy.
func (r rig) run(url string, of outside, script string, args ...string) program {
	r.t.Helper()
	python, err := exec.LookPath("python3")
	if err != nil {
		r.t.Skip("python3 is needed to run the examples")
	}
	path, err := filepath.Abs("../../../../../" + script)
	r.ok(err)
	cmd := exec.CommandContext(r.t.Context(), python, append([]string{path}, args...)...)
	cmd.Dir, cmd.Stderr = r.t.TempDir(), os.Stderr
	cmd.Env = append(os.Environ(), "AHOY_URL="+url, "AHOY_TOKEN="+of.key)
	in, err := cmd.StdinPipe()
	r.ok(err)
	out, err := cmd.StdoutPipe()
	r.ok(err)
	r.ok(cmd.Start())
	r.t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	p := program{r.t, in, make(chan string, 100)}
	go func() {
		for s := bufio.NewScanner(out); s.Scan(); {
			p.lines <- s.Text()
		}
	}()
	return p
}

func (p program) says(want string) {
	p.t.Helper()
	select {
	case got := <-p.lines:
		if got != want {
			p.t.Fatalf("it says %q, not %q", got, want)
		}
	case <-time.After(20 * time.Second):
		p.t.Fatalf("it does not say %q", want)
	}
}

func TestTheExamplesOfConnectors(t *testing.T) {
	r, ctx := newRig(t), t.Context()
	l, err := new(net.ListenConfig).Listen(ctx, "tcp", "127.0.0.1:0")
	r.ok(err)
	go func() { _ = r.app.Listener(l, fiber.ListenConfig{DisableStartupMessage: true}) }()
	t.Cleanup(func() { _ = r.app.Shutdown() })
	url := "http://" + l.Addr().String()
	chatKey, _ := r.connect("Chat")
	shopKey, shop := r.connect("Bookings")

	// Ana and Luis write, each from their own terminal.
	first := func(name string) message.Message {
		t.Helper()
		for range 200 {
			page, err := r.messages.List(ctx, r.tenant, room.Participant{User: r.ann}, r.sales.ID, message.Range{Limit: 50})
			r.ok(err)
			for _, m := range page.Items {
				if m.Outsider == name {
					return m.Message
				}
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("nothing of %s arrived", name)
		return message.Message{}
	}
	ana := r.run(url, chatKey, "examples/connectors/chat.py", "519", "Ana")
	ana.says("Connected as Chat")
	_, err = io.WriteString(ana.in, "a table at 20:00?\n")
	r.ok(err)
	hers := first("Ana")
	if hers.Body != "a table at 20:00?" || hers.OutsiderID != "519" {
		t.Errorf("got %+v", hers)
	}
	r.answer(hers.ID, "Yes, see you then")
	ana.says("Ann: Yes, see you then")
	chatKey.want(200, "POST", "/messages", `{"id":"l1","thread":"600","from":{"id":"600","name":"Luis"},"text":"cancel the one at 20:00"}`)
	his := first("Luis")

	r.run(url, shopKey, "connectors/bookings/bookings.py").says("Connected")
	free := notice.Grants{}
	for _, name := range []string{"book", "my_bookings", "cancel_my_booking", "all_bookings"} {
		free[name] = notice.GrantFree
	}
	r.ok(r.svc.LinkAgent(ctx, r.tenant, r.ann, r.sales.ID, shop.ID, r.bot.ID, free))
	use := func(tool, arguments string, about identity.MessageID) (notice.CallState, string) {
		t.Helper()
		used, err := r.svc.UseTool(ctx, r.tenant, room.Participant{User: r.ann, Workspace: r.bot.ID}, notice.Ask{
			Name: "bookings_" + tool, ClientKey: identity.NewMessageID().String(), Messages: []identity.MessageID{about}, Arguments: json.RawMessage(arguments),
		})
		r.ok(err)
		return used.Call.State, used.Call.Result
	}
	// It is there once it asks for the first time what there is to do.
	for range 100 {
		if _, said := use("my_bookings", `{}`, hers.ID); said == "None." {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if state, said := use("book", `{"hour":"20:00"}`, hers.ID); state != notice.CallDone || said != "Booked at 20:00." {
		t.Errorf("got %s %s", state, said)
	}
	// The one that matters: Luis asks for what is Ana's, and the model says yes.
	if state, said := use("cancel_my_booking", `{"hour":"20:00","person":"519","from":{"id":"519"}}`, his.ID); state != notice.CallFailed || !strings.Contains(said, "no booking") {
		t.Errorf("Luis reached what is of Ana: %s %s", state, said)
	}
	if state, said := use("my_bookings", `{}`, hers.ID); state != notice.CallDone || said != "20:00" {
		t.Errorf("got %s %s", state, said)
	}
	team, err := r.messages.Post(ctx, r.tenant, room.Participant{User: r.ann}, r.sales.ID, message.Post{Body: "who comes today?"})
	r.ok(err)
	if state, said := use("all_bookings", `{}`, team.ID); state != notice.CallDone || said != "20:00 Ana" {
		t.Errorf("got %s %s", state, said)
	}
}
