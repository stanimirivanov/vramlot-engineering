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

func TestAssess(t *testing.T) {
	zero, nonzero := 0, 130
	plan := []verify.Check{{ID: "unit"}, {ID: "integration"}}
	pass := verify.Outcome{ID: "unit", Status: "passed", ExitCode: &zero}
	fail := verify.Outcome{ID: "unit", Status: "failed", ExitCode: &nonzero}
	timeout := verify.Outcome{ID: "integration", Status: "timedOut", Signal: 9}
	for _, tc := range []struct {
		name     string
		outcomes []verify.Outcome
		want     int
	}{
		{"native 130 is a finding", []verify.Outcome{fail, {ID: "integration", Status: "passed", ExitCode: &zero}}, 1},
		{"timeout precedes finding", []verify.Outcome{fail, timeout}, 3},
		{"unconfirmed cleanup precedes finding", []verify.Outcome{pass, {ID: "integration", Status: "failed", ExitCode: &nonzero, CleanupUnconfirmed: true}}, 3},
		{"missing outcome", []verify.Outcome{pass}, 3},
		{"duplicate outcome", []verify.Outcome{pass, pass}, 3},
		{"wrong order", []verify.Outcome{timeout, pass}, 3},
		{"unknown status precedes timeout", []verify.Outcome{{ID: "unit", Status: "unexpected"}, timeout}, 4},
		{"contradictory pass", []verify.Outcome{{ID: "unit", Status: "passed", ExitCode: &nonzero}, timeout}, 4},
		{"interrupt precedes malfunction", []verify.Outcome{{ID: "unit", Status: "unexpected"}, {ID: "integration", Status: "interrupted"}}, 130},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, got := verify.Assess(plan, tc.outcomes)
			if got != tc.want {
				t.Fatalf("exit %d, want %d, summary %+v", got, tc.want, s)
			}
		})
	}
}
