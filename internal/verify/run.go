package verify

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

	"golang.org/x/sys/unix"
)

// Run owns the CLI's subprocesses for one sequential invocation. As a Linux
// subreaper it inherits orphaned grandchildren, even inside a container whose
// init process does not reap them.
func Run(ctx context.Context, root string, selected []Check) ([]Outcome, error) {
	if err := unix.Prctl(unix.PR_SET_CHILD_SUBREAPER, 1, 0, 0, 0); err != nil {
		return nil, errors.New("cannot enable child process cleanup")
	}
	outcomes := make([]Outcome, 0, len(selected))
	previousPassed := false
	for _, c := range selected {
		var o Outcome
		switch {
		case ctx.Err() != nil:
			o = Outcome{ID: c.ID, Status: blocked, Message: "run interrupted"}
		case c.After != "" && !previousPassed:
			o = Outcome{ID: c.ID, Status: blocked, Message: fmt.Sprintf("requires passing check %q", c.After)}
		default:
			o = assessCheck(c, runCheck(ctx, root, c))
		}
		previousPassed = o.Status == passed
		outcomes = append(outcomes, o)
	}
	return outcomes, nil
}

// A native command may echo credentials from its arguments, environment or
// files. Drain without storing or replaying arbitrary bytes.
type byteCount int64

func (n *byteCount) Write(p []byte) (int, error) {
	*n += byteCount(len(p))
	return len(p), nil
}

// Split the cleanup allowance so a helper holding an inherited pipe cannot
// consume the time needed to stop and reap it.
const drainLimit = 250 * time.Millisecond
const reapLimit = time.Second - drainLimit

func runCheck(parent context.Context, root string, c Check) observation {
	ctx, cancel := context.WithTimeout(parent, time.Duration(c.TimeoutMS)*time.Millisecond)
	defer cancel()
	start := time.Now()
	cmd := exec.CommandContext(ctx, c.Command[0], c.Command[1:]...)
	cmd.Dir = root
	var stdout, stderr byteCount
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return unix.Kill(-cmd.Process.Pid, unix.SIGKILL) }
	cmd.WaitDelay = drainLimit
	err := cmd.Run()
	obs := observation{
		timedOut:    ctx.Err() == context.DeadlineExceeded,
		stdoutBytes: int64(stdout), stderrBytes: int64(stderr),
	}
	if state := cmd.ProcessState; state != nil {
		// Even a zero native exit can leave a pipe open past WaitDelay.
		obs.outputFailed = state.Success() && err != nil
		if code := state.ExitCode(); code >= 0 {
			obs.exitCode = &code
		} else {
			obs.signal = int(state.Sys().(syscall.WaitStatus).Signal())
		}
		obs.cleanupFailed = !reapDescendants()
	}
	obs.interrupted = parent.Err() != nil
	obs.durationMS = time.Since(start).Milliseconds()
	return obs
}

// The direct child has already been waited for. Reap any remaining descendants
// before the next check, including helpers that left the original process group.
func reapDescendants() bool {
	deadline := time.Now().Add(reapLimit)
	for time.Now().Before(deadline) {
		pid, err := unix.Wait4(-1, nil, unix.WNOHANG, nil)
		switch {
		case err == unix.ECHILD:
			return true
		case err == unix.EINTR || pid > 0:
			continue
		case err != nil:
			return false
		}
		// Still-live children cannot have their PIDs reused until we reap
		// them. Killing one may orphan more children, so check again.
		files, _ := filepath.Glob("/proc/self/task/*/children")
		for _, file := range files {
			data, _ := os.ReadFile(file)
			for _, field := range strings.Fields(string(data)) {
				if child, err := strconv.Atoi(field); err == nil && child > 0 {
					unix.Kill(child, unix.SIGKILL)
				}
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	return false
}
