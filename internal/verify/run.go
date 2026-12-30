package verify

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// Run owns the CLI's working directory and subprocesses for one invocation.
// As a Linux subreaper it inherits orphaned grandchildren, even inside a
// container whose init process does not reap them.
func Run(ctx context.Context, root string, selected []Check) ([]Outcome, error) {
	// CommandContext searches PATH before Cmd.Dir takes effect. Search from
	// the consumer root, including Go's refusal of implicit relative matches.
	if err := os.Chdir(root); err != nil {
		return nil, errors.New("cannot enter consumer root")
	}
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
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var obs observation
	runWithOutput(ctx, cmd, &obs)
	// The check context retains the first cancellation cause. A later
	// interrupt still determines the invocation exit and blocks future checks.
	cause := ctx.Err()
	obs.timedOut = cause == context.DeadlineExceeded
	obs.interrupted = cause == context.Canceled
	if state := cmd.ProcessState; state != nil {
		if code := state.ExitCode(); code >= 0 {
			obs.exitCode = &code
		} else {
			obs.signal = int(state.Sys().(syscall.WaitStatus).Signal())
		}
		obs.cleanupFailed = !reapDescendants()
	}
	obs.durationMS = time.Since(start).Milliseconds()
	return obs
}

// Cmd.Wait prioritizes a nonzero exit over a pipe error. Own the pipes so
// both facts survive, and discard native output without retaining its bytes.
func runWithOutput(ctx context.Context, cmd *exec.Cmd, obs *observation) {
	stdout, outWriter, err := os.Pipe()
	if err != nil {
		return
	}
	stderr, errWriter, err := os.Pipe()
	if err != nil {
		stdout.Close()
		outWriter.Close()
		return
	}
	cmd.Stdout, cmd.Stderr = outWriter, errWriter
	done := make(chan error, 2)
	drain := func(r *os.File, count *int64) {
		var err error
		*count, err = io.Copy(io.Discard, r)
		r.Close()
		done <- err
	}
	go drain(stdout, &obs.stdoutBytes)
	go drain(stderr, &obs.stderrBytes)
	cancelled := ctx.Done()
	cmd.Cancel = func() error {
		// Run waits for this callback. Once the group has been stopped,
		// allow the readers to drain the last buffered bytes.
		cancelled = nil
		unix.Kill(-cmd.Process.Pid, unix.SIGKILL)
		// The leader may have moved out of its original group.
		return cmd.Process.Kill()
	}
	cmd.Run()
	outWriter.Close()
	errWriter.Close()

	timer := time.NewTimer(drainLimit)
	defer timer.Stop()
	for pending := 2; pending > 0; {
		select {
		case err := <-done:
			obs.outputFailed = obs.outputFailed || err != nil
			pending--
			continue
		case <-cancelled:
			// Cancellation arrived after the leader exited. End drainage
			// now and reap the adopted tree, even across group changes.
		case <-timer.C:
		}
		timer.Stop()
		cancelled = nil
		stdout.Close()
		stderr.Close()
	}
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
