//go:build unix

package cli

import (
	"context"
	"os"
	"os/exec"
	"syscall"
)

// programName is what this program is called where it is published.
const programName = "ahoy"

// configDir is the folder of the user where this program keeps its files.
func configDir() (string, error) { return os.UserConfigDir() }

// parent returns what tells the process that started this one, which is another
// once it ended.
func parent() func() int { return os.Getppid }

func command(ctx context.Context, program string, args ...string) (*exec.Cmd, error) {
	return exec.CommandContext(ctx, program, args...), nil
}

func patiently(try func() error) error { return try() }

// replaceProgram puts a program in the place of one that may be running.
func replaceProgram(file string, program []byte) error { return replace(file, program, 0o755) }

// apart gives the program a process group, so that what it started ends with it.
func apart(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

func endAll(cmd *exec.Cmd) { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }

// endGently asks the program and its children to end.
func endGently(cmd *exec.Cmd) error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
