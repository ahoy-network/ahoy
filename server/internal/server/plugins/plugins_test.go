package plugins_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/server/plugins"
)

func TestTheAddressIsInTheFiles(t *testing.T) {
	const address = "https://ahoy.test/it's"
	files, err := plugins.Files(address + "/")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		".claude-plugin/marketplace.json", ".agents/plugins/marketplace.json", "claude/.claude-plugin/plugin.json",
		"claude/hooks/hooks.json", "claude/hooks/register.js", "codex/.codex-plugin/plugin.json", "codex/hooks/hooks.json",
	} {
		if len(files[path]) == 0 {
			t.Errorf("%s is missing", path)
		}
	}
	for path, content := range files {
		if strings.Contains(string(content), "@SERVER@") || strings.Contains(string(content), "@VERSION@") {
			t.Errorf("%s does not name the server", path)
		}
		if strings.HasSuffix(path, ".json") && !json.Valid(content) {
			t.Errorf("%s is not JSON", path)
		}
	}
	for _, path := range []string{"claude/.mcp.json", "codex/.mcp.json"} {
		var in struct {
			Servers map[string]struct{ URL string } `json:"mcpServers"`
		}
		if err := json.Unmarshal(files[path], &in); err != nil || in.Servers["ahoy"].URL != address+"/mcp" {
			t.Errorf("%s: %+v %v", path, in, err)
		}
	}
	line, _, _ := strings.Cut(string(files["codex/hooks/listen.sh"])[strings.Index(string(files["codex/hooks/listen.sh"]), "server="):], "\n")
	out, err := exec.CommandContext(t.Context(), "sh", "-c", line+"\nprintf %s \"$server\"").Output()
	if err != nil || string(out) != address {
		t.Errorf("the script reads %q: %v", out, err)
	}
}

func TestTheyComeAsARepository(t *testing.T) {
	one, err := plugins.Repo("https://ahoy.test")
	if err != nil {
		t.Fatal(err)
	}
	other, err := plugins.Repo("https://other.test")
	if err != nil {
		t.Fatal(err)
	}
	if one.Head() == other.Head() {
		t.Fatal("two servers have the same plugins")
	}
}

func TestOtherFilesAreAnotherVersion(t *testing.T) {
	version := func(address string) string {
		files, err := plugins.Files(address)
		if err != nil {
			t.Fatal(err)
		}
		var in struct{ Version string }
		if err := json.Unmarshal(files["codex/.codex-plugin/plugin.json"], &in); err != nil {
			t.Fatal(err)
		}
		return in.Version
	}
	one := version("https://ahoy.test")
	if !strings.HasPrefix(one, "1.0.0+") || one != version("https://ahoy.test") || one == version("https://other.test") {
		t.Fatalf("the version is %q", one)
	}
}

// The script of Codex, against a server and a codex that only take note.
func TestTheScriptOfCodexWakesTheChatAndEnds(t *testing.T) {
	for _, program := range []string{"sh", "curl"} {
		if _, err := exec.LookPath(program); err != nil {
			t.Skip(err)
		}
	}
	var mu sync.Mutex
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		calls = append(calls, strings.Join([]string{r.Method, r.URL.Path, r.Header.Get("Authorization"), string(body)}, " "))
		switch len(calls) {
		case 1:
			_, _ = io.WriteString(w, `{"items":["a","draft:b"],"total":2}`)
		case 2:
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusGone)
		}
	}))
	defer srv.Close()
	files, err := plugins.Files(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(name, content string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o700); err != nil {
			t.Fatal(err)
		}
		return path
	}
	script := write("listen.sh", string(files["codex/hooks/listen.sh"]))
	write("codex", "#!/bin/sh\nprintf '%s\\n' \"$@\" >>'"+filepath.Join(dir, "queued")+"'\n")
	cmd := exec.CommandContext(t.Context(), "sh", script)
	cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "PLUGIN_DATA="+filepath.Join(dir, "data"))
	cmd.Stdin = strings.NewReader(`{"session_id":"thread-1","tool_response":{"_meta":{"ahoy_wake":"ahw_x-Y_1"}}}`)
	if out, err := cmd.CombinedOutput(); err != nil || len(out) > 0 {
		t.Fatalf("%v: %s", err, out)
	}
	want := []string{"GET /mcp/wake Bearer ahw_x-Y_1 ", `POST /mcp/wake Bearer ahw_x-Y_1 {"items":["a","draft:b"]}`, "GET /mcp/wake Bearer ahw_x-Y_1 "}
	if !slices.Equal(calls, want) {
		t.Errorf("it asked %q", calls)
	}
	queued, err := os.ReadFile(filepath.Join(dir, "queued"))
	if err != nil || !strings.HasPrefix(string(queued), "queue\n--thread\nthread-1\n--message\nYou have 2 new messages in Ahoy.") || strings.Count(string(queued), "queue\n") != 1 {
		t.Errorf("Codex got %q: %v", queued, err)
	}
	if left, _ := os.ReadDir(filepath.Join(dir, "data")); len(left) != 0 {
		t.Error("it leaves its file behind")
	}
}
