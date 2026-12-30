package verify

import "fmt"

const (
	passed      = "passed"
	failed      = "failed"
	incomplete  = "incomplete"
	timedOut    = "timedOut"
	interrupted = "interrupted"
	blocked     = "blocked"
)

// Outcome records one selected check. A missing exit code means that the
// process never started or was terminated by a signal.
type Outcome struct {
	Tests              *TestReport `json:"tests,omitempty"`
	Tool               *Tool       `json:"tool,omitempty"`
	ID                 string      `json:"id"`
	Status             string      `json:"status"`
	ExitCode           *int        `json:"exitCode,omitempty"`
	Signal             int         `json:"signal,omitempty"`
	DurationMS         int64       `json:"durationMs"`
	Message            string      `json:"message,omitempty"`
	CleanupUnconfirmed bool        `json:"cleanupUnconfirmed,omitempty"`
	OutputIncomplete   bool        `json:"outputIncomplete,omitempty"`
	StdoutBytes        int64       `json:"-"`
	StderrBytes        int64       `json:"-"`
}

type Summary struct {
	Total       int `json:"total"`
	Passed      int `json:"passed"`
	Failed      int `json:"failed"`
	Incomplete  int `json:"incomplete"`
	Blocked     int `json:"blocked"`
	TimedOut    int `json:"timedOut"`
	Interrupted int `json:"interrupted"`
}

type observation struct {
	tests         *TestReport
	testGap       string
	setupErr      error
	exitCode      *int
	signal        int
	durationMS    int64
	interrupted   bool
	timedOut      bool
	cleanupFailed bool
	outputFailed  bool
	stdoutBytes   int64
	stderrBytes   int64
}

func assessCheck(c Check, obs observation) Outcome {
	o := Outcome{
		Tests: obs.tests,
		ID:    c.ID, ExitCode: obs.exitCode, Signal: obs.signal, DurationMS: obs.durationMS,
		StdoutBytes: obs.stdoutBytes, StderrBytes: obs.stderrBytes,
		CleanupUnconfirmed: obs.cleanupFailed, OutputIncomplete: obs.outputFailed,
	}
	switch {
	case obs.interrupted:
		o.Status = interrupted
	case obs.setupErr != nil:
		o.Status, o.Message = incomplete, obs.setupErr.Error()
	case obs.timedOut:
		o.Status, o.Message = timedOut, fmt.Sprintf("exceeded %d ms", c.TimeoutMS)
	case obs.signal != 0:
		o.Status, o.Message = incomplete, "terminated by signal"
	case obs.exitCode == nil:
		o.Status, o.Message = incomplete, fmt.Sprintf("cannot start %q", c.Command[0])
	case obs.outputFailed && *obs.exitCode != 0:
		o.Status, o.Message = failed, obs.testGap
	case obs.testGap != "":
		o.Status, o.Message = incomplete, obs.testGap
	case *obs.exitCode != 0:
		o.Status = failed
	case obs.outputFailed || obs.cleanupFailed:
		o.Status = incomplete
	default:
		o.Status = passed
	}
	if obs.outputFailed {
		if o.Message != "" {
			o.Message += ". "
		}
		o.Message += "could not finish draining child output"
	}
	return o
}

// Compare the names in declaration order. A successful file or package
// alone cannot account for a missing test.
func (c Check) testGap(report *TestReport, exit int) string {
	if len(c.RequiredTests) == 0 {
		return ""
	}
	if report == nil || report.Source != c.TestSource || len(report.Results) != len(c.RequiredTests) {
		return "missing or inconsistent test report"
	}
	failures := 0
	for i, result := range report.Results {
		if result.Name != c.RequiredTests[i] {
			return "unexpected test identity"
		}
		switch result.Status {
		case passed:
		case failed:
			failures++
		default:
			return fmt.Sprintf("required test %q %s", result.Name, result.Status)
		}
	}
	if report.FailedChildTests < 0 || report.FailedChildTests > 0 && !c.recursiveGoTests() ||
		report.Total != len(report.Results) || report.Failed != failures || report.Skipped != 0 ||
		report.Passed != report.Total-failures || (exit == 0) != (failures == 0 && report.FailedChildTests == 0) {
		return "test counts or native exit disagree with required results"
	}
	return ""
}

// Assess computes the local process status for the selected scope only.
func Assess(selected []Check, outcomes []Outcome, inputs *Inputs) (Summary, int) {
	s := Summary{Total: len(selected)}
	evidenceGap := s.Total == 0 || s.Total != len(outcomes) || inputs == nil ||
		inputs.Revision == "" || inputs.SourceSHA256 == "" || inputs.ManifestSHA256 == "" ||
		inputs.PlanSHA256 == "" || inputs.Git.missing("git") || len(inputs.Issues) > 0
	malfunction := inputs != nil && inputs.HarnessFailure
	for i, o := range outcomes {
		if i >= s.Total || o.ID != selected[i].ID || o.CleanupUnconfirmed || o.OutputIncomplete {
			evidenceGap = true
		}
		if o.ExitCode != nil && i < len(selected) {
			c := selected[i]
			if len(c.Command) == 0 || o.Tool.missing(c.Command[0]) || c.testGap(o.Tests, *o.ExitCode) != "" ||
				c.RequiresProvider && (inputs == nil || !inputs.Provider.Ready()) {
				evidenceGap = true
			}
		}
		switch o.Status {
		case passed:
			if o.ExitCode == nil || *o.ExitCode != 0 || o.Signal != 0 {
				malfunction = true
			}
			s.Passed++
		case failed:
			s.Failed++
		case incomplete:
			s.Incomplete++
		case blocked:
			s.Blocked++
		case timedOut:
			s.TimedOut++
		case interrupted:
			s.Interrupted++
		default:
			malfunction = true
		}
	}
	code := 0
	switch {
	case malfunction:
		code = 4
	case evidenceGap || s.Incomplete+s.Blocked+s.TimedOut > 0:
		code = 3
	case s.Failed > 0:
		code = 1
	}
	return s, ExecutionExit(code, s.Interrupted > 0, nil)
}

// ExecutionExit combines the local assessment with cancellation and harness
// errors, including those outside an individual check (setup and reporting).
func ExecutionExit(code int, cancelled bool, err error) int {
	if cancelled || code == 130 {
		return 130
	}
	if err != nil {
		return 4
	}
	return code
}
