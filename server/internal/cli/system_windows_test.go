package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The mode of a file does not close it here: its folder does.
func TestOtherUsersCannotReadTheCredential(t *testing.T) {
	dir, err := configDir()
	if err != nil {
		t.Fatal(err)
	}
	c := &CLI{Dir: filepath.Join(dir, "ahoy-test")}
	t.Cleanup(func() { _ = os.RemoveAll(c.Dir) })
	if err := c.save(credential{Server: "https://ahoy.test", Secret: "x"}); err != nil {
		t.Fatal(err)
	}
	path, _ := c.path()
	// By their number, because their names change with the language of Windows:
	// everyone, who signed in, and the users of this computer.
	for _, sid := range []string{"*S-1-1-0", "*S-1-5-11", "*S-1-5-32-545"} {
		out, err := exec.Command("icacls", path, "/findsid", sid).CombinedOutput()
		if err != nil || strings.Contains(string(out), "SID Found") {
			t.Errorf("%s may read it: %v %s", sid, err, out)
		}
	}
	out, _ := exec.Command("icacls", path).CombinedOutput()
	t.Logf("%s", out)
}

func TestNoNameOfTheCredentialIsShared(t *testing.T) {
	dir := t.TempDir()
	c := &CLI{Dir: filepath.Join(dir, "a long name of ahoy")}
	if err := c.save(credential{Server: "https://ahoy.test", Secret: "x"}); err != nil {
		t.Fatal(err)
	}
	junction := filepath.Join(dir, "junction")
	if out, err := exec.Command("cmd", "/d", "/c", "mklink", "/J", junction, c.Dir).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	path, _ := c.path()
	for _, name := range []string{
		path,
		strings.ToUpper(path),
		path + "::$DATA",
		path + ".",
		`\\?\` + path,
		`\\.\` + path,
		`\\localhost\` + strings.Replace(path, ":", "$", 1),
		filepath.Join(junction, "credentials.json"),
		filepath.Join(dir, "ALONGN~1", "credentials.json"),
	} {
		in, _, err := c.shareable(name)
		if err == nil {
			_ = in.Close()
			t.Errorf("%s is shared", name)
			continue
		}
		t.Logf("%s: %v", name, err)
	}
}

// What npm installs: a script that hands what it gets to a program.
func TestAScriptGetsWhatItIsGiven(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "José A & co (x86)")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(dir, "codex.cmd")
	if err := os.WriteFile(script, []byte("@echo off\r\n\""+os.Args[0]+"\" %*\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(roleVar, "echo")
	for _, args := range [][]string{
		{"plugin", "list"},
		{"mcp", "add", "--", `C:\Users\José A\ahoy.exe`, `C:\a folder\`, "", "a&b|c>d^e!f"},
		{"queue", "--message", wakeText(2)},
	} {
		raw, err := ask(t.Context(), script, args...)
		var got []string
		if err != nil || json.Unmarshal(raw, &got) != nil || !slices.Equal(got, args) {
			t.Errorf("given %q it got %q %v", args, raw, err)
		}
	}
	for _, bad := range []string{`a"b`, "%PATH%", "a\nb"} {
		if _, err := ask(t.Context(), script, bad); err == nil {
			t.Errorf("%q is not refused", bad)
		}
	}
}
