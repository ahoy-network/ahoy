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
