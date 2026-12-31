package cli

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"
)

const (
	// programName is what this program is called where it is published.
	programName = "ahoy.exe"

	createNoWindow   = 0x08000000
	sharingViolation = syscall.Errno(32)
)

// configDir is the folder of the user that does not follow them to other
// computers: the credential is of this one. Windows lets no other user in,
// except administrators.
func configDir() (string, error) { return os.UserCacheDir() }

// parent returns what tells the process that started this one, and 0 once it
// ended: Windows gives an orphan no other parent.
func parent() func() int {
	pid := os.Getppid()
	h, err := syscall.OpenProcess(syscall.SYNCHRONIZE, false, uint32(pid))
	if err != nil && !errors.Is(err, syscall.ERROR_ACCESS_DENIED) {
		pid = 0
	}
	return func() int {
		if err == nil {
			if is, _ := syscall.WaitForSingleObject(h, 0); is == syscall.WAIT_OBJECT_0 {
				return 0
			}
		}
		return pid
	}
}

// unseen keeps a program from opening a window when this one has none to share.
func unseen(cmd *exec.Cmd) *exec.Cmd {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow}
	return cmd
}

// patiently tries again for a second: Windows refuses to replace, read or delete
// a file for as long as another program has it open. It says that access is
// denied when the file is about to go.
func patiently(try func() error) error {
	for pause := time.Millisecond; ; pause *= 2 {
		err := try()
		if pause > time.Second || !errors.Is(err, sharingViolation) && !errors.Is(err, syscall.ERROR_ACCESS_DENIED) {
			return err
		}
		time.Sleep(pause)
	}
}

// replaceProgram puts a program in the place of one that may be running.
// Windows refuses that, but lets it change its name: what is left of it goes
// with a later update.
func replaceProgram(file string, program []byte) error {
	next := file + ".new-" + uuid.NewString()
	if err := replace(next, program, 0o755); err != nil {
		return err
	}
	defer func() { _ = os.Remove(next) }()
	before := file + ".old-" + uuid.NewString()
	move := func(from, to string) error { return patiently(func() error { return os.Rename(from, to) }) }
	if err := move(file, before); err != nil {
		return err
	}
	if err := move(next, file); err != nil {
		return errors.Join(err, move(before, file))
	}
	there, _ := os.ReadDir(filepath.Dir(file))
	for _, f := range there {
		if strings.HasPrefix(f.Name(), filepath.Base(file)+".old-") {
			_ = os.Remove(filepath.Join(filepath.Dir(file), f.Name()))
		}
	}
	return nil
}

func apart(*exec.Cmd) {}

// endAll ends the program and what it started.
func endAll(cmd *exec.Cmd) {
	_ = unseen(exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid))).Run()
}

func endGently(cmd *exec.Cmd) error { return cmd.Process.Kill() }
