package main_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type response struct {
	SchemaVersion      int
	EngineeringVersion string
	Command            string
	ExitCode           int
	Message            string
	Root               string
	ManifestSchema     int
	Plan               []struct {
		ID            string
		Executable    string
		ArgumentCount int
	}
}

func decode(t *testing.T, output string) response {
	t.Helper()
	var got response
	if err := json.Unmarshal([]byte(output), &got); err != nil {
		t.Fatalf("want one JSON result, got %q: %v", output, err)
	}
	if got.SchemaVersion != 1 || got.EngineeringVersion == "" {
		t.Fatalf("missing or unsupported result identity: %s", output)
	}
	return got
}

func manifest(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "engineering.toml"), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

// Keep discovery independent of symlinks and manifests above the test directory.
func consumerRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestCLI(t *testing.T) {
	bin := t.TempDir()
	install := exec.Command("go", "install", ".")
	install.Env = append(os.Environ(), "GOBIN="+bin)
	if out, err := install.CombinedOutput(); err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}

	run := func(t *testing.T, dir string, wantExit int, args ...string) string {
		t.Helper()
		cmd := exec.Command(filepath.Join(bin, "vramlot-eng"), args...)
		cmd.Dir = dir
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		if err := cmd.Run(); err != nil {
			var exit *exec.ExitError
			if !errors.As(err, &exit) {
				t.Fatal(err)
			}
		}
		if cmd.ProcessState.ExitCode() != wantExit {
			t.Fatalf("%q: exit %d, want %d\nstdout: %s\nstderr: %s", args, cmd.ProcessState.ExitCode(), wantExit, &stdout, &stderr)
		}
		if stderr.Len() != 0 {
			t.Fatalf("%q: unexpected stderr: %s", args, &stderr)
		}
		return stdout.String()
	}

	t.Run("outside a checkout", func(t *testing.T) {
		dir := t.TempDir()
		help := run(t, dir, 0, "--help")
		for _, word := range []string{"vramlot-eng", "plan", "--root", "--format", "--version"} {
			if !strings.Contains(help, word) {
				t.Errorf("help missing %q: %s", word, help)
			}
		}
		version := strings.TrimSpace(run(t, dir, 0, "--version"))
		got := decode(t, run(t, dir, 0, "--version", "--format=json"))
		if version != "vramlot-eng "+got.EngineeringVersion || got.Message != version {
			t.Fatalf("version mismatch: %q, %+v", version, got)
		}
		if got := decode(t, run(t, dir, 0, "--format", "json", "--help")); got.Message != strings.TrimSpace(help) {
			t.Fatal("help differs between human and JSON formats")
		}
	})

	marker := filepath.Join(t.TempDir(), "ran")
	valid := fmt.Sprintf(`schema = 1
[[checks]]
id = "unit"
command = ["touch", %q]
[[checks]]
id = "syntax"
command = ["uninstalled-tool", "private argument", ""]
`, marker)
	t.Cleanup(func() {
		if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("planning must never create %s (stat: %v)", marker, err)
		}
	})

	t.Run("inspect without execution", func(t *testing.T) {
		root := consumerRoot(t)
		manifest(t, root, valid)
		sub := filepath.Join(root, "a", "b")
		if err := os.MkdirAll(sub, 0700); err != nil {
			t.Fatal(err)
		}
		explicit := run(t, t.TempDir(), 0, "plan", "--root", root, "--format", "json")
		discovered := run(t, sub, 0, "--format=json", "plan")
		if explicit != discovered {
			t.Fatalf("explicit %s differs from discovered %s", explicit, discovered)
		}
		got := decode(t, explicit)
		if got.Command != "plan" || got.ExitCode != 0 || got.Root != root || got.ManifestSchema != 1 ||
			len(got.Plan) != 2 || got.Plan[0].ID != "unit" || got.Plan[0].Executable != "touch" ||
			got.Plan[1].ID != "syntax" || got.Plan[1].ArgumentCount != 2 {
			t.Fatalf("unexpected plan: %s", explicit)
		}
		human := run(t, sub, 0, "plan")
		for _, word := range []string{root, "unit", "touch", "syntax", "uninstalled-tool"} {
			if !strings.Contains(human, word) {
				t.Errorf("human plan missing %q: %s", word, human)
			}
		}
		if strings.Contains(human+explicit, "private argument") || strings.Contains(human+explicit, marker) {
			t.Error("argument values exposed")
		}
	})

	invalid := func(t *testing.T, dir, diagnostic string, args ...string) {
		t.Helper()
		output := run(t, dir, 2, args...)
		got := decode(t, output)
		if got.ExitCode != 2 || !strings.Contains(got.Message, diagnostic) || len(got.Plan) != 0 ||
			strings.Contains(output, "private") || strings.Contains(output, marker) {
			t.Errorf("want %q and no partial plan or values, got %s", diagnostic, output)
		}
	}

	t.Run("invalid manifest", func(t *testing.T) {
		for _, tc := range []struct{ name, input, diagnostic string }{
			{"V06 empty plan", "schema = 1\nchecks = []", "at least one"},
			{"V07 duplicate ID", strings.Replace(valid, "syntax", "unit", 1), "unit"},
			{"V08 unknown check field", valid + "extra = 'private value'", "extra"},
			{"V08 unknown top-level field", "build = 'private value'\n" + valid, "build"},
			{"field case", valid + "ID = 'other'", "ID"},
			{"V08 wrong case and type", valid + "ID = 7", "checks.ID"},
			{"V08 wrong top-level case and type", "Schema = 'bad'\n" + valid, "Schema"},
			{"unsupported schema", strings.Replace(valid, "schema = 1", "schema = 42", 1), "42"},
			{"missing schema", strings.TrimPrefix(valid, "schema = 1\n"), "schema"},
			{"bad TOML", valid + "bad = [", "engineering.toml"},
			{"blank ID", valid + "\n[[checks]]\nid=' '\ncommand=['x']", "id"},
			{"missing command", valid + "\n[[checks]]\nid='last'", "command"},
			{"empty command", valid + "\n[[checks]]\nid='last'\ncommand=[]", "command"},
			{"blank executable", valid + "\n[[checks]]\nid='last'\ncommand=[' ']", "command"},
			{"wrong command type", valid + "\n[[checks]]\nid='last'\ncommand='private value'", "command"},
			{"nul in argument", valid + "\n[[checks]]\nid='last'\ncommand=['x',\"\\u0000\"]", "command"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				root := consumerRoot(t)
				manifest(t, root, tc.input)
				invalid(t, root, tc.diagnostic, "plan", "--format", "json")
			})
		}
	})

	t.Run("root selection", func(t *testing.T) {
		outer := consumerRoot(t)
		inner := filepath.Join(outer, "inner")
		if err := os.Mkdir(inner, 0700); err != nil {
			t.Fatal(err)
		}
		manifest(t, outer, valid)
		invalid(t, inner, "engineering.toml", "plan", "--root=.", "--format=json")
		manifest(t, inner, valid)
		invalid(t, inner, "--root", "plan", "--format", "json")
		for _, root := range []string{outer, inner} {
			got := decode(t, run(t, inner, 0, "--root", root, "plan", "--format=json"))
			if got.Root != root {
				t.Fatalf("selected %q, want %q", got.Root, root)
			}
		}
		if err := os.Mkdir(filepath.Join(inner, ".git"), 0700); err != nil {
			t.Fatal(err)
		}
		if got := decode(t, run(t, inner, 0, "plan", "--format=json")); got.Root != inner {
			t.Fatalf("crossed repository boundary: %s", got.Root)
		}
	})

	t.Run("no inheritance across worktrees", func(t *testing.T) {
		outer := consumerRoot(t)
		manifest(t, outer, valid)
		worktree := filepath.Join(outer, "worktree")
		if err := os.Mkdir(worktree, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(worktree, ".git"), []byte("gitdir: elsewhere"), 0600); err != nil {
			t.Fatal(err)
		}
		invalid(t, worktree, "engineering.toml", "plan", "--format=json")
	})

	t.Run("root must survive JSON encoding", func(t *testing.T) {
		root := filepath.Join(consumerRoot(t), "broken\xff")
		if err := os.Mkdir(root, 0700); err != nil {
			t.Fatal(err)
		}
		manifest(t, root, valid)
		invalid(t, root, "UTF-8", "plan", "--format=json")
	})

	t.Run("invalid request still produces one JSON result", func(t *testing.T) {
		root := consumerRoot(t)
		manifest(t, root, valid)
		for _, tc := range []struct {
			args []string
			want string
		}{
			{[]string{"plan", "--root", ".", "--root=.", "--format", "json"}, "--root"},
			{[]string{"--root=.", "--format=json", "plan", "--root", "."}, "--root"},
			{[]string{"plan", "--root", "--format", "json"}, "--root"},
			{[]string{"--format=json", "plan", "--root="}, "--root"},
			{[]string{"plan", "--unknown=private", "--format=json"}, "option"},
			{[]string{"plan", "--format=human", "--format", "json"}, "--format"},
			{[]string{"plan", "--format=json", "--format", "human"}, "--format"},
			{[]string{"plan", "extra", "--format=json"}, "command"},
			{[]string{"verify", "--format=json"}, "command"},
			{[]string{"--format=json"}, "command"},
			{[]string{"--help", "--root", ".", "--format=json"}, "--root"},
		} {
			t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
				invalid(t, root, tc.want, tc.args...)
			})
		}
	})

	t.Run("human error goes to stderr", func(t *testing.T) {
		root := consumerRoot(t)
		manifest(t, root, valid+"unexpected = 'private value'")
		cmd := exec.Command(filepath.Join(bin, "vramlot-eng"), "plan", "--format=human")
		cmd.Dir = root
		stdout, err := cmd.Output()
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 2 || len(stdout) != 0 {
			t.Fatalf("expected exit 2 with empty stdout, got %v, %q", err, stdout)
		}
		if !bytes.Contains(exit.Stderr, []byte("unexpected")) || bytes.Contains(exit.Stderr, []byte("private")) {
			t.Fatalf("unexpected diagnostic: %s", exit.Stderr)
		}
	})

	t.Run("closed output pipe", func(t *testing.T) {
		reader, writer, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		defer writer.Close()
		if err := reader.Close(); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(filepath.Join(bin, "vramlot-eng"), "--version", "--format=json")
		cmd.Dir = t.TempDir()
		cmd.Stdout = writer
		var exit *exec.ExitError
		if err := cmd.Run(); !errors.As(err, &exit) || exit.ExitCode() != 4 {
			t.Fatalf("want write failure exit 4, got %v", err)
		}
	})
}
