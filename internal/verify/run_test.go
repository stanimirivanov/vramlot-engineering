package verify_test

import (
	"path/filepath"
	"testing"

	"github.com/stanimirivanov/vramlot-engineering/internal/verify"
)

func TestRunMissingRoot(t *testing.T) {
	selected := []verify.Check{{ID: "unit"}, {ID: "integration", After: "unit"}}
	plan := verify.Plan{Root: filepath.Join(t.TempDir(), "missing"), Checks: selected}
	outcomes, _, err := plan.Run(t.Context(), selected)
	if err == nil || len(outcomes) != 2 {
		t.Fatalf("want two blocked checks and a setup error, got %+v, %v", outcomes, err)
	}
	for i, id := range []string{"unit", "integration"} {
		o := outcomes[i]
		if o.ID != id || o.Status != "blocked" || o.ExitCode != nil || o.Signal != 0 {
			t.Errorf("unexpected outcome for %s: %+v", id, o)
		}
	}
}
