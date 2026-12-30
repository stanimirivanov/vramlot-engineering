package verify

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

// Tool identifies a direct executable. Unknown programs are identified by
// their bytes without inventing and running a version command.
type Tool struct {
	Path    string `json:"path"`
	SHA256  string `json:"sha256"`
	Version string `json:"version,omitempty"`
}

var versionLine = map[string]*regexp.Regexp{
	"git":  regexp.MustCompile(`^git version [0-9][0-9A-Za-z.+_-]*$`),
	"go":   regexp.MustCompile(`^go version go[0-9][0-9A-Za-z.+_-]* [a-z0-9]+/[a-z0-9]+$`),
	"node": regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+[0-9A-Za-z.+_-]*$`),
}

// Resolve from the consumer root, after Chdir. Keep the command's original
// path and argv[0] for execution, including when it names a symlink.
func executable(ctx context.Context, cmd *exec.Cmd) (*Tool, error) {
	if cmd.Err != nil {
		return nil, errors.New("cannot locate executable")
	}
	// exec.Command only checks executability during PATH search. An
	// explicit path must also remain executable through the final walk.
	if _, err := exec.LookPath(cmd.Path); err != nil {
		return nil, errors.New("cannot access executable")
	}
	path, err := filepath.EvalSymlinks(cmd.Path)
	if err == nil {
		path, err = filepath.Abs(path)
	}
	if err != nil || !utf8.ValidString(path) {
		return nil, errors.New("cannot resolve executable")
	}
	tool := &Tool{Path: path}
	tool.SHA256, err = fileDigest(ctx, path, make([]byte, 32<<10))
	if err != nil {
		return tool, errors.New("cannot read executable")
	}
	return tool, nil
}

// Fingerprint selected programs before any check can replace another's
// executable. Only eligible checks may run a version probe.
func initialTools(ctx context.Context, selected []Check) map[string]*Tool {
	initial := make(map[string]*Tool)
	for _, c := range selected {
		name := c.Command[0]
		if _, ok := initial[name]; !ok {
			// A missing tool is diagnosed at use. Blocked checks stay blocked.
			initial[name], _ = executable(ctx, exec.Command(name))
		}
	}
	return initial
}

func (t *Tool) versionName(command string) string {
	name := filepath.Base(command)
	if versionLine[name] == nil {
		name = filepath.Base(t.Path)
	}
	return name
}

func (t *Tool) missing(command string) bool {
	if t == nil || t.Path == "" || t.SHA256 == "" {
		return true
	}
	pattern := versionLine[t.versionName(command)]
	return pattern != nil && !pattern.MatchString(t.Version)
}

func (in *Inputs) recheckVersions(ctx context.Context, selected []Check, outcomes []Outcome) {
	for i, o := range outcomes {
		if o.Tool == nil || o.Tool.Version == "" {
			continue
		}
		// Avoid executing a replacement program just to ask for its version.
		cmd := exec.Command(selected[i].Command[0])
		tool, err := executable(ctx, cmd)
		if err != nil || tool.Path != o.Tool.Path || tool.SHA256 != o.Tool.SHA256 ||
			in.readVersion(ctx, cmd, tool) != nil || tool.Version != o.Tool.Version {
			in.Issues = append(in.Issues, fmt.Sprintf("check %q: version changed or cannot be confirmed", o.ID))
		}
	}
}

// A probe can change itself or an earlier tool. Resolve and hash again
// after every subprocess, including Git, has finished. Run no more probes.
func (in *Inputs) recheckExecutables(ctx context.Context, selected []Check, outcomes []Outcome) {
	confirm := func(label, command string, before *Tool) {
		// A missing version does not invalidate the original byte observation.
		if before == nil || before.Path == "" || before.SHA256 == "" {
			return
		}
		tool, err := executable(ctx, exec.Command(command))
		if err != nil || tool.Path != before.Path || tool.SHA256 != before.SHA256 {
			in.Issues = append(in.Issues, label+" executable changed or cannot be re-identified")
		}
	}
	confirm("Git", "git", in.Git)
	for i, o := range outcomes {
		confirm(fmt.Sprintf("check %q:", o.ID), selected[i].Command[0], o.Tool)
	}
}

func (in *Inputs) identify(ctx context.Context, cmd *exec.Cmd) (*Tool, error) {
	tool, err := executable(ctx, cmd)
	if err != nil {
		return tool, err
	}
	return tool, in.readVersion(ctx, cmd, tool)
}

func (in *Inputs) readVersion(ctx context.Context, cmd *exec.Cmd, tool *Tool) error {
	name := tool.versionName(cmd.Path)
	if pattern := versionLine[name]; pattern != nil {
		flag := "--version"
		if name == "go" {
			flag = "version"
		}
		line, ok := in.probe(ctx, cmd.Path, flag)
		if !ok || !pattern.MatchString(line) {
			return errors.New("cannot identify " + name + " version")
		}
		tool.Version = line
	}
	return nil
}

// Metadata commands share the check runner's cancellation, draining and
// descendant cleanup. Reject oversized responses without retaining them.
const maxProbe = 16 << 10

type boundedOutput struct {
	strings.Builder
	limit int
}

func (b *boundedOutput) Write(p []byte) (int, error) {
	n := len(p)
	if left := b.limit - b.Len(); left > 0 {
		b.Builder.Write(p[:min(left, n)])
	}
	return n, nil
}

func (in *Inputs) probe(parent context.Context, path string, args ...string) (string, bool) {
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	cmd := exec.Command(path, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var obs observation
	buf := boundedOutput{limit: maxProbe}
	err := runWithOutput(ctx, cmd, &obs, &buf)
	name := fmt.Sprintf("%q %s probe", filepath.Base(path), args[0])
	if obs.cleanupFailed {
		in.Issues = append(in.Issues, name+": could not confirm process cleanup")
	}
	if obs.outputFailed {
		in.Issues = append(in.Issues, name+": incomplete output")
	}
	if err != nil {
		if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			in.HarnessFailure = true
		}
		in.Issues = append(in.Issues, name+": "+err.Error())
		return "", false
	}
	if cmd.ProcessState == nil || !cmd.ProcessState.Success() || obs.stdoutBytes > maxProbe || obs.cleanupFailed || obs.outputFailed {
		return "", false
	}
	return strings.TrimSuffix(buf.String(), "\n"), true
}
