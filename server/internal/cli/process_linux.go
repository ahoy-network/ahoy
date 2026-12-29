package cli

import (
	"context"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const reapEvery = time.Minute

// guard keeps the credential of the bot from the program it runs, which has the
// same user: without this, that one could read it in /proc.
func guard() error {
	if _, _, errno := syscall.RawSyscall(syscall.SYS_PRCTL, syscall.PR_SET_DUMPABLE, 0, 0); errno != 0 {
		return errno
	}
	return nil
}

// reap lets go of the processes that lost their parent and ended. The first
// process of a container is left with them. The ones this program started have
// who waits for them.
func reap(ctx context.Context) {
	if os.Getpid() != 1 {
		return
	}
	for sleep(ctx, reapEvery) == nil {
		found, err := os.ReadDir("/proc")
		if err != nil {
			return
		}
		for _, d := range found {
			pid, err := strconv.Atoi(d.Name())
			if err != nil || !abandoned(pid) {
				continue
			}
			_, _ = syscall.Wait4(pid, nil, syscall.WNOHANG, nil)
		}
	}
}

// abandoned reports whether a process ended, belongs to this one and was not
// started by it: those lead a group of their own.
func abandoned(pid int) bool {
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return false
	}
	// The name, in parentheses, may have spaces.
	f := strings.Fields(string(raw[strings.LastIndexByte(string(raw), ')')+1:]))
	return len(f) > 2 && f[0] == "Z" && f[1] == "1" && f[2] != strconv.Itoa(pid)
}
