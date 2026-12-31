package cli

import (
	"context"
	"errors"
	"fmt"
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

// command is a program that opens no window when this one has none to share. npm
// installs programs as scripts of cmd, which takes the first and the last quote
// of a line away: with a space in the path of one, it would look for half of it.
// So it gets a pair to take, and what it would change inside of quotes is refused.
func command(ctx context.Context, program string, args ...string) (*exec.Cmd, error) {
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow}
	switch strings.ToLower(filepath.Ext(program)) {
	case ".cmd", ".bat":
	default:
		return cmd, nil
	}
	var line strings.Builder
	for _, s := range append([]string{program}, args...) {
		if strings.ContainsAny(s, "\"%\r\n") {
			return nil, fmt.Errorf("%s cannot be given %q", filepath.Base(program), s)
		}
		ending := s[len(strings.TrimRight(s, `\`)):] // a program would read \" as a quote
		line.WriteString(` "` + s + ending + `"`)
	}
	shell := filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe")
	run := exec.CommandContext(ctx, shell)
	run.SysProcAttr = cmd.SysProcAttr
	run.SysProcAttr.CmdLine = `cmd.exe /d /s /c "` + line.String()[1:] + `"`
	return run, nil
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
	taskkill := filepath.Join(os.Getenv("SystemRoot"), "System32", "taskkill.exe")
	if end, err := command(context.Background(), taskkill, "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)); err == nil {
		_ = end.Run()
	}
}

func endGently(cmd *exec.Cmd) error { return cmd.Process.Kill() }
