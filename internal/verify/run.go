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

func (p *Plan) prepare() error {
	root := p.Root
	// exec.Command searches PATH before Cmd.Dir takes effect. Search from
	// the consumer root, including Go's refusal of implicit relative matches.
	if err := os.Chdir(root); err != nil {
		return errors.New("cannot enter consumer root")
	}
	// Chdir leaves the caller's PWD intact. Getwd can prefer that logical
	// path, and metadata probes inherit it. Use the same physical root as
	// the checks so "../tool" resolves from the directory we entered.
	if err := os.Setenv("PWD", root); err != nil {
		return errors.New("cannot set consumer working directory")
	}
	if err := unix.Prctl(unix.PR_SET_CHILD_SUBREAPER, 1, 0, 0, 0); err != nil {
		return errors.New("cannot enable child process cleanup")
	}
	return nil
}

// Run owns the CLI's working directory and subprocesses for one invocation.
// As a Linux subreaper it inherits orphaned grandchildren, even inside a
// container whose init process does not reap them.
// Run returns one outcome per selected check, even on setup failure.
// A global failure blocks the whole selection and returns one shared error.
func (p *Plan) Run(ctx context.Context, selected []Check) ([]Outcome, *Inputs, error) {
	if err := p.prepare(); err != nil {
		return blockedChecks(selected), nil, err
	}
	root := p.Root
	inputs := p.observe(ctx)
	if needsProvider(selected) {
		inputs.Provider = p.ProviderStatus(ctx)
	}
	initial := initialTools(ctx, selected)
	outcomes := make([]Outcome, 0, len(selected))
	var setupErr error
	previousPassed := false
	for _, c := range selected {
		var o Outcome
		switch {
		case ctx.Err() != nil:
			o = Outcome{ID: c.ID, Status: blocked, Message: "run interrupted"}
		case c.After != "" && !previousPassed:
			o = Outcome{ID: c.ID, Status: blocked, Message: fmt.Sprintf("requires passing check %q", c.After)}
		case c.RequiresProvider && !inputs.Provider.Ready():
			o = Outcome{ID: c.ID, Status: blocked, Message: inputs.Provider.Message}
		default:
			// A previous check may have replaced the provider. Block before
			// even running a version probe of the dependent command.
			if c.RequiresProvider {
				if current := p.ProviderStatus(ctx); !current.Ready() {
					o = Outcome{ID: c.ID, Status: blocked, Message: current.Message}
					break
				}
			}
			cmd := exec.Command(c.Command[0], c.Command[1:]...)
			tool, err := inputs.identify(ctx, cmd)
			if err != nil {
				inputs.Issues = append(inputs.Issues, fmt.Sprintf("check %q: %v", c.ID, err))
			}
			before := initial[c.Command[0]]
			if tool != nil && (before == nil || tool.Path != before.Path || tool.SHA256 != before.SHA256) {
				inputs.Issues = append(inputs.Issues, fmt.Sprintf("check %q: executable changed before use", c.ID))
			}
			// A version probe is itself a process. Detect changes during
			// identification before handing the path to the command.
			if c.RequiresProvider {
				if current := p.ProviderStatus(ctx); !current.Ready() {
					o = Outcome{ID: c.ID, Status: incomplete, Tool: tool, Message: current.Message}
					break
				}
				cmd.Env = append(os.Environ(), "VRAMLOT_PROVIDER="+inputs.Provider.Path,
					"VRAMLOT_PROVIDER_SHA256="+inputs.Provider.Pin.SHA256)
			}
			obs := runCheck(ctx, root, c, cmd)
			o = assessCheck(c, obs)
			o.Tool = tool
			if setupErr == nil {
				setupErr = obs.setupErr
			}
		}
		previousPassed = o.Status == passed
		outcomes = append(outcomes, o)
	}
	if ctx.Err() == nil {
		inputs.recheckVersions(ctx, selected, outcomes)
		inputs.compare(p.observe(ctx))
		inputs.recheckExecutables(ctx, selected, outcomes)
		if inputs.Provider.Ready() && !p.ProviderStatus(ctx).Ready() {
			inputs.Issues = append(inputs.Issues, "provider changed during execution")
		}
	}
	return outcomes, inputs, setupErr
}

func blockedChecks(selected []Check) []Outcome {
	outcomes := make([]Outcome, len(selected))
	for i, c := range selected {
		outcomes[i] = Outcome{ID: c.ID, Status: blocked}
	}
	return outcomes
}

// Split the cleanup allowance so a helper holding an inherited pipe cannot
// consume the time needed to stop and reap it.
const drainLimit = 250 * time.Millisecond
const reapLimit = time.Second - drainLimit

func runCheck(parent context.Context, root string, c Check, cmd *exec.Cmd) observation {
	ctx, cancel := context.WithTimeout(parent, time.Duration(c.TimeoutMS)*time.Millisecond)
	defer cancel()
	start := time.Now()
	cmd.Dir = root
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var obs observation
	var output io.Writer = io.Discard
	report := boundedOutput{limit: maxTestReport}
	if len(c.RequiredTests) > 0 {
		output = &report
		if c.goTests() {
			obs.testGap = c.goSourceGap()
		} else if info, err := os.Lstat(c.TestSource); err != nil || !info.Mode().IsRegular() {
			// Node can accept a directory and silently run a different file.
			obs.testGap = "expected a regular test source file"
		}
	}
	// The check context retains the first cancellation cause. A later
	// interrupt still determines the invocation exit and blocks future checks.
	switch err := runWithOutput(ctx, cmd, &obs, output); err {
	case context.DeadlineExceeded:
		obs.timedOut = true
	case context.Canceled:
		obs.interrupted = true
	default:
		obs.setupErr = err
	}
	if state := cmd.ProcessState; state != nil {
		if code := state.ExitCode(); code >= 0 {
			obs.exitCode = &code
		} else {
			obs.signal = int(state.Sys().(syscall.WaitStatus).Signal())
		}
	}
	if len(c.RequiredTests) > 0 && obs.testGap == "" && obs.exitCode != nil && !obs.timedOut && !obs.interrupted {
		if obs.stdoutBytes > maxTestReport {
			obs.testGap = "test output exceeded the limit"
		} else {
			obs.tests, obs.testGap = c.readTests(report.String(), *obs.exitCode)
		}
	}
	obs.durationMS = time.Since(start).Milliseconds()
	return obs
}

// Cmd.Wait prioritizes a nonzero exit over a pipe error. Own the pipes so
// both facts survive. Return any harness setup error or the cancellation
// cause observed before reaping.
func runWithOutput(ctx context.Context, cmd *exec.Cmd, obs *observation, output io.Writer) error {
	stdout, outWriter, err := os.Pipe()
	if err != nil {
		return fmt.Errorf("cannot create stdout pipe (%w)", err)
	}
	stderr, errWriter, err := os.Pipe()
	if err != nil {
		stdout.Close()
		outWriter.Close()
		return fmt.Errorf("cannot create stderr pipe (%w)", err)
	}
	cmd.Stdout, cmd.Stderr = outWriter, errWriter
	if err = ctx.Err(); err == nil {
		err = cmd.Start()
	}
	outWriter.Close()
	errWriter.Close()
	if err != nil {
		stdout.Close()
		stderr.Close()
		// Start still needs descriptors for stdin and process creation.
		// Report the system error without exposing command details.
		var errno syscall.Errno
		if errors.As(err, &errno) && (errno == syscall.EMFILE || errno == syscall.ENFILE) {
			return fmt.Errorf("cannot prepare child process (%w)", errno)
		}
		return ctx.Err()
	}

	done := make(chan error, 2)
	drain := func(r *os.File, dest io.Writer, count *int64) {
		var err error
		*count, err = io.Copy(dest, r)
		done <- err
	}
	go drain(stdout, output, &obs.stdoutBytes)
	go drain(stderr, io.Discard, &obs.stderrBytes)

	pending := 2
	waitForOutput := func(cancelled <-chan struct{}) {
		timer := time.NewTimer(drainLimit)
		defer timer.Stop()
		for pending > 0 {
			select {
			case err := <-done:
				obs.outputFailed = obs.outputFailed || err != nil
				pending--
			case <-cancelled:
				return
			case <-timer.C:
				return
			}
		}
	}
	reap := func() {
		cmd.Wait()
		if !reapDescendants() {
			obs.cleanupFailed = true
		}
	}

	leader := cmd.Process
	exited := make(chan error, 1)
	go func() { exited <- waitForExit(leader.Pid) }()
	var cause error
	select {
	case <-ctx.Done():
		// Stop the tree, including adopted helpers, before allowing time
		// for the readers to collect the last buffered bytes.
		cause = ctx.Err()
		unix.Kill(-leader.Pid, unix.SIGKILL)
		leader.Kill() // The leader may have changed groups.
		obs.cleanupFailed = <-exited != nil
		reap()
		waitForOutput(nil)
	case err := <-exited:
		if err != nil {
			// Without a confirmed child we cannot safely signal a numeric group.
			leader.Kill()
			obs.cleanupFailed = true
		} else {
			waitForOutput(ctx.Done())
		}
		// Cancellation and the last drain may be ready together. Stop the
		// group before releasing its ID, even if the drain won the select.
		cause = ctx.Err()
		if err == nil && (cause != nil || pending > 0) {
			unix.Kill(-leader.Pid, unix.SIGKILL)
		}
		reap()
	}
	obs.outputFailed = obs.outputFailed || pending > 0
	stdout.Close()
	stderr.Close()
	for ; pending > 0; pending-- {
		<-done
	}
	return cause
}

// Observe exit without reaping. Until Cmd.Wait, the leader's PID stays
// reserved so a signal to the original group cannot target a recycled ID.
func waitForExit(pid int) error {
	var info unix.Siginfo
	for {
		err := unix.Waitid(unix.P_PID, pid, &info, unix.WEXITED|unix.WNOWAIT, nil)
		if err != unix.EINTR {
			return err
		}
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
				if child, err := strconv.Atoi(field); err == nil && child > 1 {
					// An adopted helper may lead a separate group. Stop that
					// group together, never a group the helper merely joined.
					if group, err := unix.Getpgid(child); err == nil && group == child {
						unix.Kill(-group, unix.SIGKILL)
					}
					unix.Kill(child, unix.SIGKILL)
				}
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	return false
}
