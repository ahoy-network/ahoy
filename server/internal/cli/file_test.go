package cli_test

import (
	"bytes"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// shelf is where the server keeps files. It takes four bytes at a time.
type shelf struct {
	mu   sync.Mutex
	name string
	size int
	data []byte
	fail int // the next parts that fail
}

func (s *shelf) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail > 0 && r.Method != http.MethodPost {
		s.fail--
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	if r.Header.Get("Ahoy-Session") == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	up := func() {
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "f-1", "ready": len(s.data) == s.size, "part_bytes": 4})
	}
	switch r.Method {
	case http.MethodPost:
		var in struct {
			Name string
			Size int
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		if in.Name == "refused.txt" {
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, `{"error":{"code":"FORBIDDEN","message":"this agent is not allowed to send files"}}`)
			return
		}
		s.name, s.size, s.data = in.Name, in.Size, nil
		up()
	case http.MethodPut:
		raw, _ := io.ReadAll(r.Body)
		s.data = append(s.data[:offset], raw...)
		up()
	case http.MethodGet:
		w.Header().Set("Ahoy-File-Size", strconv.Itoa(len(s.data)))
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": s.name}))
		_, _ = w.Write(s.data[offset:min(offset+4, len(s.data))])
	}
}

func TestMCPMovesFilesBetweenTheMachineAndTheServer(t *testing.T) {
	g, m, files := newGateway(t), newMachine(t), &shelf{}
	relayed := g.Config.Handler
	g.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/mcp/files") {
			files.ServeHTTP(w, r)
			return
		}
		relayed.ServeHTTP(w, r)
	})
	signIn(t, m, g.URL, secret)
	m.Wait = pause(time.Millisecond)
	c := &chat{}
	c.start(t, m)
	s, err := c.connect(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	tools, err := s.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, x := range tools.Tools {
		names = append(names, x.Name)
	}
	if got := strings.Join(names, " "); got != "echo upload_file download_file" {
		t.Fatalf("tools: %s", got)
	}
	call := func(name string, args map[string]any) (map[string]any, string) {
		t.Helper()
		res, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		text := res.Content[0].(*mcp.TextContent).Text
		if res.IsError {
			return nil, text
		}
		return res.StructuredContent.(map[string]any), ""
	}
	dir := t.TempDir()
	put := func(name, text string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}

	files.fail = 2
	got, failed := call("upload_file", map[string]any{"path": put("plan.txt", "the whole plan")})
	if failed != "" || got["file_id"] != "f-1" || files.name != "plan.txt" || string(files.data) != "the whole plan" {
		t.Fatalf("upload: %v %s %q", got, failed, files.data)
	}
	link := filepath.Join(dir, "innocent.txt")
	if err := os.Symlink(filepath.Join(m.Dir, "credentials.json"), link); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(dir, "other.txt")
	if err := os.Link(filepath.Join(m.Dir, "credentials.json"), other); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		other:                                    "not shared",
		"plan.txt":                               "absolute",
		dir:                                      "ZIP",
		filepath.Join(dir, "none"):               "cannot be read",
		filepath.Join(m.Dir, "credentials.json"): "not shared",
		link:                                     "not shared",
		put("refused.txt", "x"):                  "not allowed to send files",
	} {
		if _, failed := call("upload_file", map[string]any{"path": path}); !strings.Contains(failed, want) {
			t.Errorf("%s: want %q, got %q", path, want, failed)
		}
	}

	folder := t.TempDir()
	files.name = "../../.zshrc"
	for _, want := range []string{"zshrc", "zshrc (1)"} {
		got, failed := call("download_file", map[string]any{"file_id": "f-1", "folder": folder})
		if failed != "" || got["path"] != filepath.Join(folder, want) {
			t.Fatalf("download: %v %s", got, failed)
		}
		raw, err := os.ReadFile(filepath.Join(folder, want))
		if err != nil || !bytes.Equal(raw, files.data) {
			t.Fatalf("saved: %q %v", raw, err)
		}
	}
	left, err := os.ReadDir(folder)
	if err != nil || len(left) != 2 {
		t.Fatalf("nothing else is left there: %v %v", left, err)
	}
	for _, args := range []map[string]any{{"file_id": "f-1", "folder": "here"}, {"folder": folder}, {"file_id": "f-1", "folder": filepath.Join(folder, "none")}} {
		if _, failed := call("download_file", args); failed == "" {
			t.Errorf("want a refusal: %v", args)
		}
	}
}
