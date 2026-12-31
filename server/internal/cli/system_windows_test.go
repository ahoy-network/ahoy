package cli

import (
	"os"
	"os/exec"
	"path/filepath"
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
