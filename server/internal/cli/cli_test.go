package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/cli"
)

const secret = "ahm_tenant_the-secret"

// ahoy is a server that answers each poll with the next of polls, and then
// with the credential.
type ahoy struct {
	*httptest.Server
	polls     []answer
	begun     answer
	loggedOut []string
	logout    int // status of a logout; zero is 204
	name      string
}

type answer struct {
	status int
	body   string
}

func refused(status int, code string) answer {
	return answer{status, `{"error":{"code":"` + code + `","message":"it says ` + code + `"}}`}
}

func newAhoy(t *testing.T, polls ...answer) *ahoy {
	t.Helper()
	a := &ahoy{polls: polls, begun: answer{200, `{"device_code":"dev-1","user_code":"ABCD-EFGH","verification_uri":"https://iam.test/device",
		"verification_uri_complete":"https://iam.test/device?user_code=ABCD-EFGH","expires_in":600,"interval":5}`}}
	write := func(w http.ResponseWriter, x answer) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(x.status)
		_, _ = w.Write([]byte(x.body))
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /auth/device", func(w http.ResponseWriter, _ *http.Request) { write(w, a.begun) })
	mux.HandleFunc("POST /auth/device/token", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			DeviceCode string `json:"device_code"`
			Name       string `json:"name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.DeviceCode != "dev-1" {
			t.Errorf("poll: %+v %v", in, err)
		}
		a.name = in.Name
		if len(a.polls) > 0 {
			next := a.polls[0]
			a.polls = a.polls[1:]
			write(w, next)
			return
		}
		write(w, answer{201, `{"machine":{"name":"` + in.Name + `"},"user":{"name":"Ann","email":"ann@acme.test"},"secret":"` + secret + `"}`})
	})
	mux.HandleFunc("GET /auth/device", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+secret {
			write(w, refused(401, "AUTHORIZATION"))
			return
		}
		write(w, answer{200, `{"machine":"desk","user":{"name":"Ann","email":"ann@acme.test"},"servers":[{"slug":"acme","name":"Acme","handle":"ann"},{"slug":"labs","name":"Labs","handle":"anna"}]}`})
	})
	mux.HandleFunc("POST /auth/device/logout", func(w http.ResponseWriter, r *http.Request) {
		if a.logout != 0 {
			write(w, refused(a.logout, "NOPE"))
			return
		}
		a.loggedOut = append(a.loggedOut, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		w.WriteHeader(204)
	})
	a.Server = httptest.NewServer(mux)
	t.Cleanup(a.Close)
	return a
}

const windows = runtime.GOOS == "windows"

func onUnix(t *testing.T) {
	t.Helper()
	if windows {
		t.Skip("not on Windows")
	}
}

type machine struct {
	*cli.CLI
	out, err bytes.Buffer
	opened   []string
	waits    []time.Duration
}

func newMachine(t *testing.T) *machine {
	t.Helper()
	m := &machine{}
	m.CLI = cli.New(&m.out, &m.err)
	m.Dir = filepath.Join(t.TempDir(), "ahoy")
	m.Open = func(url string) error { m.opened = append(m.opened, url); return errors.New("no browser here") }
	m.Wait = func(ctx context.Context, d time.Duration) error { m.waits = append(m.waits, d); return ctx.Err() }
	m.Hostname = func() (string, error) { return "desk.local", nil }
	return m
}

func (m *machine) run(t *testing.T, want int, args ...string) string {
	t.Helper()
	m.out.Reset()
	m.err.Reset()
	if got := m.Run(t.Context(), args); got != want {
		t.Fatalf("ahoy %s: exit %d, want %d\n%s%s", strings.Join(args, " "), got, want, m.out.String(), m.err.String())
	}
	return m.out.String() + m.err.String()
}

func (m *machine) stored(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(m.Dir, "credentials.json"))
	if errors.Is(err, os.ErrNotExist) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestLoginKeepsTheCredentialForThisUserOnly(t *testing.T) {
	a, m := newAhoy(t), newMachine(t)
	said := m.run(t, 0, "login", "--server", a.URL+"/")
	for _, want := range []string{"https://iam.test/device?user_code=ABCD-EFGH", "ABCD-EFGH", "Ann (ann@acme.test)", `"desk"`} {
		if !strings.Contains(said, want) {
			t.Errorf("%q is not in:\n%s", want, said)
		}
	}
	if strings.Contains(said, secret) {
		t.Fatal("the secret is on screen")
	}
	if len(m.opened) != 1 || a.name != "desk" {
		t.Fatalf("opened %v as %q", m.opened, a.name)
	}
	info, err := os.Stat(filepath.Join(m.Dir, "credentials.json"))
	if err != nil || !windows && info.Mode().Perm() != 0o600 {
		t.Fatalf("credential file: %v %v", info, err)
	}
	if left, _ := os.ReadDir(m.Dir); len(left) != 1 {
		t.Fatalf("files left behind: %v", left)
	}
	if said := m.run(t, 0, "whoami"); !strings.Contains(said, "Ann") || !strings.Contains(said, a.URL) || !strings.Contains(said, "labs (Labs), as anna") {
		t.Fatalf("whoami: %s", said)
	}
}

func TestLoginWaitsAsLongAsTheServerAsks(t *testing.T) {
	a, m := newAhoy(t, refused(422, "authorization_pending"), refused(422, "slow_down"), answer{502, "bad gateway"}), newMachine(t)
	m.run(t, 0, "login", "--server", a.URL, "--name", "Ann's laptop")
	want := []time.Duration{5 * time.Second, 5 * time.Second, 10 * time.Second, 10 * time.Second}
	if len(m.waits) != len(want) {
		t.Fatalf("waits: %v", m.waits)
	}
	for i := range want {
		if m.waits[i] != want[i] {
			t.Fatalf("waits: %v, want %v", m.waits, want)
		}
	}
	if a.name != "Ann's laptop" {
		t.Fatalf("name: %q", a.name)
	}
}

func TestLoginThatDoesNotFinishKeepsNothing(t *testing.T) {
	pending := make([]answer, 200)
	broken := make([]answer, 5)
	for i := range pending {
		pending[i] = refused(422, "authorization_pending")
	}
	for i := range broken {
		broken[i] = answer{503, "down"}
	}
	for name, c := range map[string]struct {
		polls []answer
		says  string
	}{
		"denied":      {[]answer{refused(422, "access_denied")}, "it says access_denied"},
		"expired":     {[]answer{refused(422, "expired_token")}, "it says expired_token"},
		"nobody came": {pending, "expired"},
		"server down": {broken, "not available"},
	} {
		t.Run(name, func(t *testing.T) {
			a, m := newAhoy(t, c.polls...), newMachine(t)
			if said := m.run(t, 1, "login", "--server", a.URL); !strings.Contains(said, c.says) {
				t.Fatalf("said %s", said)
			}
			if m.stored(t) != "" {
				t.Fatal("a credential was stored")
			}
		})
	}
}

func TestLoginThatCannotBeStoredIsRevoked(t *testing.T) {
	onUnix(t) // the mode of a folder does not close it on Windows
	a, m := newAhoy(t), newMachine(t)
	if err := os.Mkdir(m.Dir, 0o500); err != nil { // nothing can be written in it
		t.Fatal(err)
	}
	m.run(t, 1, "login", "--server", a.URL)
	if len(a.loggedOut) != 1 || a.loggedOut[0] != secret {
		t.Fatalf("revoked: %v", a.loggedOut)
	}
}

func TestLoginAgainReplacesTheEarlierOne(t *testing.T) {
	a, m := newAhoy(t), newMachine(t)
	m.run(t, 0, "login", "--server", a.URL)
	m.run(t, 0, "login") // the server is remembered
	if len(a.loggedOut) != 1 || a.loggedOut[0] != secret {
		t.Fatalf("revoked: %v", a.loggedOut)
	}
}

func TestLogoutEndsItAtTheServerFirst(t *testing.T) {
	a, m := newAhoy(t), newMachine(t)
	m.run(t, 0, "login", "--server", a.URL)
	a.logout = 503
	m.run(t, 1, "logout")
	if m.stored(t) == "" {
		t.Fatal("forgotten while it is still valid")
	}
	a.logout = 401 // revoked from the web
	m.run(t, 0, "logout")
	if m.stored(t) != "" {
		t.Fatal("still stored")
	}
	for _, command := range []string{"logout", "whoami"} {
		if said := m.run(t, 1, command); !strings.Contains(said, "ahoy login") {
			t.Fatalf("%s: %s", command, said)
		}
	}
}

func TestTheServerAddressIsChecked(t *testing.T) {
	for address, says := range map[string]string{
		"http://ahoy.example.com":         "use https",
		"ahoy.example.com":                "https://ahoy.example.com",
		"ftp://ahoy.example.com":          "https://ahoy.example.com",
		"https://user:pw@ahoy.test":       "not the address",
		"https://ahoy.test/?next=x":       "not the address",
		"":                                "--server",
		"https://127.0.0.1:1/unreachable": "cannot be reached",
	} {
		if said := newMachine(t).run(t, 1, "login", "--server", address); !strings.Contains(said, says) {
			t.Errorf("%q: %s", address, said)
		}
	}
}

func TestWhatIsNotAnAhoyServerIsSaid(t *testing.T) {
	a, m := newAhoy(t), newMachine(t)
	for _, c := range []struct {
		begun answer
		says  string
	}{
		{answer{404, "<html>"}, "does not answer like an Ahoy server"},
		{answer{200, "<html>"}, "does not answer like an Ahoy server"},
	} {
		a.begun = c.begun
		if said := m.run(t, 1, "login", "--server", a.URL); !strings.Contains(said, c.says) {
			t.Errorf("%+v: %s", c.begun, said)
		}
	}
	to := httptest.NewServer(http.RedirectHandler("https://www.ahoy.test/", http.StatusMovedPermanently))
	defer to.Close()
	if said := m.run(t, 1, "login", "--server", to.URL); !strings.Contains(said, "redirects to https://www.ahoy.test/") {
		t.Errorf("redirect: %s", said)
	}
}

func TestWhatTheServerSaysCannotDriveTheTerminal(t *testing.T) {
	// ESC, BEL, a new line and a right-to-left override.
	const evil = `\u001b]0;x\u0007\u001b[2J\nSigned out\u202e`
	a, m := newAhoy(t), newMachine(t)
	check := func(said string) {
		t.Helper()
		if strings.ContainsAny(said, "\x1b\x07\u202e") || strings.Contains(said, "\nSigned out") {
			t.Errorf("reached the terminal: %q", said)
		}
	}
	a.begun = answer{200, `{"device_code":"dev-1","user_code":"AB` + evil + `","verification_uri":"https://iam.test/` + evil + `","expires_in":600,"interval":5}`}
	check(m.run(t, 0, "login", "--server", a.URL, "--name", `desk`))
	a.begun = answer{422, `{"error":{"code":"NOPE","message":"no ` + evil + `"}}`}
	check(m.run(t, 1, "login"))
}

func TestCommandLine(t *testing.T) {
	m := newMachine(t)
	for _, args := range [][]string{{}, {"nope"}, {"login", "--nope"}, {"logout", "now"}} {
		if said := m.run(t, 2, args...); !strings.Contains(said, "ahoy login") {
			t.Errorf("%v: %s", args, said)
		}
	}
	for _, args := range [][]string{{"help"}, {"login", "--help"}, {"version"}} {
		m.run(t, 0, args...)
	}
}

func setVersion(t *testing.T, v string) {
	t.Helper()
	before := cli.Version
	cli.Version = v
	t.Cleanup(func() { cli.Version = before })
}
