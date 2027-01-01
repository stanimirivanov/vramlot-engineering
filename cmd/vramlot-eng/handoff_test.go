//go:build rehearsal

package main_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stanimirivanov/vramlot-engineering/internal/recordjson"
	"github.com/stanimirivanov/vramlot-engineering/internal/verify"
)

// A reviewer supplies a public, single-commit fixture and an independently
// reviewed addition. Neither the decision nor the bundle lives in Git.
type uiHandoff struct {
	Revision        string `json:"revision"`
	Owner           string `json:"owner"`
	InventorySHA256 string `json:"inventorySHA256"`
	Addition        string `json:"addition"`
	Bundle          []byte `json:"bundle"`
}

// Apply only after preparing the baseline provider. Return the appended
// checks so the omission control can retain them on the same revision.
func (r *runnerCase) applyHandoff(t *testing.T) string {
	t.Helper()
	file := os.Getenv("VRAMLOT_HANDOFF")
	if file == "" {
		return ""
	}
	var h uiHandoff
	if !filepath.IsAbs(file) || !recordjson.Read(file, &h, false) || !regexp.MustCompile("^[0-9a-f]{40}$").MatchString(h.Revision) || providerDigest(h.Addition) != h.InventorySHA256 {
		t.Fatal("missing or inconsistent reviewer handoff")
	}
	path := filepath.Join(t.TempDir(), "ui.bundle")
	if err := os.WriteFile(path, h.Bundle, 0600); err != nil {
		t.Fatal(err)
	}
	base := git(t, r.root, "rev-parse", "HEAD")
	git(t, r.root, "bundle", "verify", path)
	git(t, r.root, "fetch", "--no-tags", path, "HEAD")
	if git(t, r.root, "rev-parse", "FETCH_HEAD") != h.Revision || git(t, r.root, "rev-list", "--parents", "-1", h.Revision) != h.Revision+" "+base {
		t.Fatal("expected the reviewed UI commit directly above the baseline")
	}
	// The exercise adds two ordinary view files and appends a single check.
	if git(t, r.root, "diff", "--name-status", base, h.Revision) != "M\tengineering.toml\nA\tview.mjs\nA\tview.test.mjs" {
		t.Fatal("unexpected UI changes")
	}
	for line := range strings.SplitSeq(git(t, r.root, "ls-tree", "-r", h.Revision), "\n") {
		if !strings.HasPrefix(line, "100644 blob ") {
			t.Fatal("expected regular non-executable files")
		}
	}
	expected := readFixture(t, r.dir, "engineering.toml")
	git(t, r.root, "checkout", "--no-overwrite-ignore", "--detach", h.Revision)
	extra, ok := strings.CutPrefix(readFixture(t, r.root, "engineering.toml"), expected)
	if !ok || strings.TrimSpace(extra) == "" || h.Addition != "schema = 1\n"+extra {
		t.Fatal("expected the exact reviewed addition after the frozen inventory")
	}
	dir := filepath.Join(r.dir, "addition")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	manifest(t, dir, h.Addition)
	delta, err := verify.LoadPlan(dir)
	if err != nil || delta.Provider != nil || len(delta.Checks) != 1 {
		t.Fatal("expected a single added UI check")
	}
	check := delta.Checks[0]
	if !slices.Equal(check.Command, []string{"node", "--test-reporter=tap", "view.test.mjs"}) || check.TestSource != "view.test.mjs" || len(check.RequiredTests) != 1 {
		t.Fatal("expected a named assertion in the native UI runner")
	}
	r.authority["addition"] = object{"owner": h.Owner, "revision": h.Revision, "inventorySHA256": h.InventorySHA256}
	return extra
}
