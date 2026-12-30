package verify_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stanimirivanov/vramlot-engineering/internal/verify"
)

func TestLoadPlan(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	const manifest = `schema = 1
[[checks]]
id = "unit"
command = ["tool", "two words", "", "$HOME", "*.go"]
`
	if err := os.WriteFile(filepath.Join(root, "engineering.toml"), []byte(manifest), 0600); err != nil {
		t.Fatal(err)
	}
	child := filepath.Join(root, "child")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	t.Run("literal arguments", func(t *testing.T) {
		plan, err := verify.LoadPlan(root)
		if err != nil {
			t.Fatal(err)
		}
		want := []string{"tool", "two words", "", "$HOME", "*.go"}
		if len(plan.Checks) != 1 || !slices.Equal(plan.Checks[0].Command, want) {
			t.Fatalf("want literal arguments %q, got %+v", want, plan.Checks)
		}
	})
	t.Run("explicit path resolves symlinks before parent traversal", func(t *testing.T) {
		link := filepath.Join(t.TempDir(), "alias")
		if err := os.Symlink(child, link); err != nil {
			t.Fatal(err)
		}
		plan, err := verify.LoadPlan(link + "/..")
		if err != nil {
			t.Fatal(err)
		}
		if plan.Root != root {
			t.Fatalf("got %q, want %q", plan.Root, root)
		}
	})
	t.Run("broken declaration cannot select a parent", func(t *testing.T) {
		if err := os.Symlink("missing.toml", filepath.Join(child, "engineering.toml")); err != nil {
			t.Fatal(err)
		}
		t.Chdir(child)
		if plan, err := verify.LoadPlan(""); err == nil {
			t.Fatalf("unexpected plan from %q", plan.Root)
		}
	})
}
