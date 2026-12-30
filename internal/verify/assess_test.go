package verify_test

import (
	"errors"
	"testing"

	"github.com/stanimirivanov/vramlot-engineering/internal/verify"
)

func TestExecutionExit(t *testing.T) {
	failure := errors.New("harness failure")
	for _, tc := range []struct {
		code        int
		interrupted bool
		err         error
		want        int
	}{
		{3, true, nil, 130},        // Interrupted between checks.
		{0, true, failure, 130},    // Setup failure during interruption.
		{130, false, failure, 130}, // Report writer failed after interruption.
		{3, false, failure, 4},
		{1, false, failure, 4},
		{3, false, nil, 3},
	} {
		if got := verify.ExecutionExit(tc.code, tc.interrupted, tc.err); got != tc.want {
			t.Errorf("ExecutionExit(%d, %t, %v) = %d, want %d", tc.code, tc.interrupted, tc.err, got, tc.want)
		}
	}
}

func observedInputs() *verify.Inputs {
	return &verify.Inputs{
		Revision: "head", SourceSHA256: "source", ManifestSHA256: "manifest", PlanSHA256: "plan",
		Git: &verify.Tool{Path: "/usr/bin/git", Version: "git version 2.53.0", SHA256: "git"},
	}
}

func TestMissingInputs(t *testing.T) {
	zero := 0
	selected := []verify.Check{{ID: "unit", Command: []string{"go", "test"}}}
	tool := &verify.Tool{Path: "/usr/bin/go", SHA256: "go", Version: "go version go1.24 linux/amd64"}
	missingGit := observedInputs()
	missingGit.Git = &verify.Tool{}
	drift := observedInputs()
	drift.Issues = []string{"source inputs changed"}
	for _, tc := range []struct {
		name   string
		inputs *verify.Inputs
		tool   *verify.Tool
	}{
		{"missing snapshot", nil, tool},
		{"missing Git", missingGit, tool},
		{"missing executable", observedInputs(), nil},
		{"missing version", observedInputs(), &verify.Tool{Path: tool.Path, SHA256: tool.SHA256}},
		{"drift", drift, tool},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := verify.Outcome{ID: "unit", Status: "passed", ExitCode: &zero, Tool: tc.tool}
			s, code := verify.Assess(selected, []verify.Outcome{o}, tc.inputs)
			if code != 3 || s.Passed != 1 {
				t.Fatalf("want preserved pass and exit 3, got %+v and %d", s, code)
			}
		})
	}
}

func TestMissingTestReport(t *testing.T) {
	zero := 0
	tool := &verify.Tool{Path: "/bin/node", SHA256: "node", Version: "v24.0.0"}
	check := verify.Check{ID: "unit", Command: []string{"node", "--test-reporter=tap", "a.mjs"}, TestSource: "a.mjs", RequiredTests: []string{"required"}}
	outcome := verify.Outcome{ID: check.ID, Status: "passed", ExitCode: &zero, Tool: tool}
	if _, code := verify.Assess([]verify.Check{check}, []verify.Outcome{outcome}, observedInputs()); code != 3 {
		t.Fatalf("exit %d with no discovery evidence", code)
	}
}

func TestAssess(t *testing.T) {
	inputs := observedInputs()
	tool := &verify.Tool{Path: "/bin/test", SHA256: "test"}
	zero, nonzero := 0, 130
	plan := []verify.Check{{ID: "unit", Command: []string{"test"}}, {ID: "integration", Command: []string{"test"}}}
	pass := verify.Outcome{ID: "unit", Status: "passed", ExitCode: &zero, Tool: tool}
	fail := verify.Outcome{ID: "unit", Status: "failed", ExitCode: &nonzero, Tool: tool}
	timeout := verify.Outcome{ID: "integration", Status: "timedOut", Signal: 9}
	for _, tc := range []struct {
		name     string
		outcomes []verify.Outcome
		want     int
	}{
		{"native 130 is a finding", []verify.Outcome{fail, {ID: "integration", Status: "passed", ExitCode: &zero, Tool: tool}}, 1},
		{"timeout precedes finding", []verify.Outcome{fail, timeout}, 3},
		{"unconfirmed cleanup precedes finding", []verify.Outcome{pass, {ID: "integration", Status: "failed", ExitCode: &nonzero, Tool: tool, CleanupUnconfirmed: true}}, 3},
		{"missing outcome", []verify.Outcome{pass}, 3},
		{"duplicate outcome", []verify.Outcome{pass, pass}, 3},
		{"wrong order", []verify.Outcome{timeout, pass}, 3},
		{"unknown status precedes timeout", []verify.Outcome{{ID: "unit", Status: "unexpected"}, timeout}, 4},
		{"contradictory pass", []verify.Outcome{{ID: "unit", Status: "passed", ExitCode: &nonzero, Tool: tool}, timeout}, 4},
		{"interrupt precedes malfunction", []verify.Outcome{{ID: "unit", Status: "unexpected"}, {ID: "integration", Status: "interrupted"}}, 130},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, got := verify.Assess(plan, tc.outcomes, inputs)
			if got != tc.want {
				t.Fatalf("exit %d, want %d, summary %+v", got, tc.want, s)
			}
		})
	}
}
