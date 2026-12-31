package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// What this program does when a test starts it again as another process.
const roleVar = "AHOY_TEST_ROLE"

func init() {
	switch os.Getenv(roleVar) {
	case "echo": // says what it was given
		_ = json.NewEncoder(os.Stdout).Encode(os.Args[1:])
		os.Exit(0)
	case "sleeper": // says that it runs, until its input ends
		_, _ = os.Stdout.WriteString("ready\n")
		_, _ = io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	case "parent": // starts an orphan and leaves it
		child := exec.Command(os.Args[0])
		child.Env = append(os.Environ(), roleVar+"=orphan")
		child.Stdout = os.Stdout
		if child.Start() != nil {
			os.Exit(1)
		}
		_, _ = io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	case "orphan": // says so once its parent ended
		now := parent()
		first := now()
		_, _ = os.Stdout.WriteString("ready\n")
		for range 200 {
			if now() != first {
				_, _ = os.Stdout.WriteString("orphan\n")
				os.Exit(0)
			}
			time.Sleep(50 * time.Millisecond)
		}
		os.Exit(1)
	}
}

// start runs a program in a role and returns once it says that it is ready.
func start(t *testing.T, program, role string) (*exec.Cmd, io.WriteCloser, io.Reader) {
	t.Helper()
	cmd := exec.Command(program)
	cmd.Env = append(os.Environ(), roleVar+"="+role)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	if _, err := io.ReadFull(out, make([]byte, len("ready\n"))); err != nil {
		t.Fatal(err)
	}
	return cmd, in, out
}

func TestAProcessKnowsThatItsParentWasKilled(t *testing.T) {
	cmd, _, out := start(t, os.Args[0], "parent")
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	said, _ := io.ReadAll(out)
	if !strings.Contains(string(said), "orphan") {
		t.Fatalf("it said %q", said)
	}
}

// An open chat runs the program while it is updated, twice here.
func TestAProgramIsReplacedWhileItRuns(t *testing.T) {
	self, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "ahoy"+filepath.Ext(os.Args[0]))
	if err := os.WriteFile(file, self, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd, in, _ := start(t, file, "sleeper")
	if err := replaceProgram(file, self); err != nil {
		t.Fatal(err)
	}
	if err := replaceProgram(file, []byte("newer")); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(file); !bytes.Equal(got, []byte("newer")) {
		t.Fatalf("it is %d bytes of something else", len(got))
	}
	_ = in.Close()
	if err := cmd.Wait(); err != nil {
		t.Fatalf("the open chat did not go on: %v", err)
	}
	// What is left of the ones before goes with the next update.
	if err := replaceProgram(file, []byte("newest")); err != nil {
		t.Fatal(err)
	}
	if left, _ := filepath.Glob(file + ".*"); len(left) != 0 {
		t.Fatalf("it leaves %q", left)
	}
}

// Notes are read by one process while another writes them.
func TestAFileIsReadWhileItIsReplaced(t *testing.T) {
	path := filepath.Join(t.TempDir(), "note")
	if err := replace(path, []byte("0"), 0o600); err != nil {
		t.Fatal(err)
	}
	stop, failed := make(chan struct{}), make(chan error, 1)
	go func() {
		defer close(failed)
		for {
			select {
			case <-stop:
				return
			default:
			}
			if raw, err := read(path); err != nil || len(raw) != 1 {
				failed <- err
				return
			}
			time.Sleep(100 * time.Microsecond)
		}
	}()
	for i := range 300 {
		if err := replace(path, []byte{byte('0' + i%10)}, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	close(stop)
	if err, bad := <-failed; bad {
		t.Fatalf("it could not be read: %v", err)
	}
}

func TestANameOfADeviceIsNotUsedForAFile(t *testing.T) {
	want := map[string]string{"NUL": "NUL", "a.txt": "a.txt"}
	if runtime.GOOS == "windows" {
		want["NUL"] = "_NUL"
	}
	for name, saved := range want {
		if got := localName(name); got != saved {
			t.Errorf("%s is saved as %s", name, got)
		}
	}
}
