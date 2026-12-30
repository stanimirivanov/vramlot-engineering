package main_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

type toolIdentity struct {
	Path, Version, SHA256 string
}

type providerState struct {
	Pin                           struct{ Version, Target, Path, SHA256 string }
	Path, SHA256, Status, Message string
}

type response struct {
	Provider           *providerState
	SchemaVersion      int
	EngineeringVersion string
	Command            string
	ExitCode           int
	Message            string
	Root               string
	ManifestSchema     int
	Scope              string
	Inputs             struct {
		Provider                                           *providerState
		Revision, SourceSHA256, PlanSHA256, ManifestSHA256 string
		Files                                              int
		Issues                                             []string
		HarnessFailure                                     bool
		Git                                                toolIdentity
	}
	Summary struct {
		Total, Passed, Failed, Incomplete, Blocked, TimedOut, Interrupted int
	}
	Checks []struct {
		ID, Status, Message string
		ExitCode            *int
		Signal              int
		OutputIncomplete    bool
		Tool                *toolIdentity
		Tests               *struct {
			Source                         string
			Total, Passed, Failed, Skipped int
			Results                        []struct{ Name, Status string }
		}
	}
	Plan []struct {
		ID            string
		Executable    string
		ArgumentCount int
		After         string
		TimeoutMS     int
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

var (
	packagePath    = flag.String("package-path", "", "absolute path of the unpacked CLI to test")
	packageSHA     = flag.String("package-sha256", "", "independently expected executable digest")
	packageVersion = flag.String("package-version", "dev", "expected CLI version")
)

func installCLI(t *testing.T) string {
	t.Helper()
	if *packagePath != "" || *packageSHA != "" || *packageVersion != "dev" {
		if !filepath.IsAbs(*packagePath) || *packageVersion == "dev" || executableIdentity(t, *packagePath)["sha256"] != *packageSHA {
			t.Fatal("expected absolute package path, matching SHA-256 and release version")
		}
		out, _ := invoke(t, *packagePath, t.TempDir(), 0, "--version", "--format=json")
		if decode(t, out).EngineeringVersion != *packageVersion {
			t.Fatal("unexpected package version")
		}
		return *packagePath
	}
	bin := t.TempDir()
	install := exec.Command("go", "install", ".")
	install.Env = append(os.Environ(), "GOBIN="+bin)
	if out, err := install.CombinedOutput(); err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	return filepath.Join(bin, "vramlot-eng")
}

func invoke(t *testing.T, cli, dir string, wantExit int, args ...string) (string, string) {
	t.Helper()
	return invokeWithin(t, 10*time.Second, cli, dir, wantExit, args...)
}

func invokeWithin(t *testing.T, timeout time.Duration, cli, dir string, wantExit int, args ...string) (string, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, cli, args...)
	cmd.Dir, cmd.WaitDelay = dir, time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != wantExit || (err != nil && wantExit == 0) {
		t.Fatalf("%q: want exit %d, got %v\nstdout: %s\nstderr: %s", args, wantExit, err, &stdout, &stderr)
	}
	return stdout.String(), stderr.String()
}

func TestCLI(t *testing.T) {
	cli := installCLI(t)
	run := func(t *testing.T, dir string, wantExit int, args ...string) string {
		t.Helper()
		stdout, stderr := invoke(t, cli, dir, wantExit, args...)
		if stderr != "" {
			t.Fatalf("%q: unexpected stderr: %s", args, stderr)
		}
		return stdout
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
		for _, word := range []string{fmt.Sprintf("%q", root), "unit", "touch", "syntax", "uninstalled-tool"} {
			if !strings.Contains(human, word) {
				t.Errorf("human plan missing %q: %s", word, human)
			}
		}
		if strings.Contains(human+explicit, "private argument") || strings.Contains(human+explicit, marker) {
			t.Error("argument values exposed")
		}
	})

	t.Run("distinct human plan rows", func(t *testing.T) {
		root := filepath.Join(consumerRoot(t), "my\nrepo")
		if err := os.Mkdir(root, 0700); err != nil {
			t.Fatal(err)
		}
		manifest(t, root, `schema = 1
[[checks]]
id = "unit  full"
command = ["test"]
[[checks]]
id = "unit"
command = ["full  test"]
`)
		human := run(t, root, 0, "plan")
		want := `  "unit  full"  "test" (arguments: 0) timeout 60000 ms
  "unit"  "full  test" (arguments: 0) timeout 60000 ms
`
		if !strings.HasSuffix(human, want) || !strings.Contains(human, `my\nrepo"`) || strings.Count(human, "\n") != 3 {
			t.Fatalf("want a single header and two distinct rows, got %q", human)
		}
	})

	invalid := func(t *testing.T, dir, diagnostic string, args ...string) string {
		t.Helper()
		output := run(t, dir, 2, args...)
		got := decode(t, output)
		if got.ExitCode != 2 || !strings.Contains(got.Message, diagnostic) || len(got.Plan) != 0 ||
			strings.Contains(output, "private") || strings.Contains(output, marker) {
			t.Errorf("want %q and no partial plan or values, got %s", diagnostic, output)
		}
		return got.Message
	}

	t.Run("syntax error locations", func(t *testing.T) {
		for _, tc := range []struct {
			name, input string
			line        int
		}{
			{"first column", "schema=1\n[[checks]]\nid='a'\ncommand=['x']\n@\n", 5},
			{"invalid escape in multiline argument", `schema=1
[[checks]]
id="unit"
command=["tool", """hello
private\q
"""]
`, 5},
			{"multiline argument with BOM and CRLF", "\uFEFFschema=1\r\n[[checks]]\r\nid='a'\r\n" +
				"command=['tool', \"\"\"first\r\nsecond\r\nprivate\\w\"\"\"]", 6},
			{"short Unicode escape before newline", `schema=1
[[checks]]
id="unit"
command=["tool", """first
private\u12
"""]
`, 5},
			{"invalid Unicode scalar before closing line", `schema=1
[[checks]]
id="unit"
command=["tool", """literal \\uD800\
private\uD800
last"""]
`, 5},
			{"unfinished escape", `schema="private\`, 1},
			{"unfinished escape on last line", "schema=1\n[[checks]]\nid='a'\n" + `command=["private\`, 4},
			{"UTF-8 byte order mark", "\uFEFFschema=1\r\n@\r\n", 2},
		} {
			t.Run(tc.name, func(t *testing.T) {
				root := consumerRoot(t)
				manifest(t, root, tc.input)
				want := fmt.Sprintf("engineering.toml:%d: invalid TOML", tc.line)
				msg := invalid(t, root, "invalid TOML", "plan", "--format=json")
				if !strings.HasSuffix(msg, want) {
					t.Errorf("want %q without a column, got %q", want, msg)
				}
			})
		}
	})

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
			{"wrong schema type", strings.Replace(valid, "schema = 1", "schema = 'private'", 1), "schema must be an integer"},
			{"table as schema", strings.Replace(valid, "schema = 1", "schema = {private = 1}", 1), "schema must be an integer"},
			{"wrong checks type", "schema = 1\nchecks = 'private'", "checks must be an array of tables"},
			{"wrong entry type", "schema = 1\nchecks = [{id='ok', command=['x']}, 'private']", "check 2 must be a table"},
			{"wrong ID type", strings.Replace(valid, `id = "syntax"`, "id = 12", 1), "check 2: id must be a string"},
			{"table as ID", strings.Replace(valid, `id = "syntax"`, "id = {private = 1}", 1), "check 2: id must be a string"},
			{"wrong argument type", strings.Replace(valid, `"private argument", ""`, `"private argument", 12`, 1), "check 2: command must be an array of strings"},
			{"table as argument", strings.Replace(valid, `"private argument"`, "{private = 1}", 1), "check 2: command must be an array of strings"},
			{"bad TOML", valid + "bad = [", "engineering.toml"},
			{"blank ID", valid + "\n[[checks]]\nid=' '\ncommand=['x']", "id"},
			{"missing command", valid + "\n[[checks]]\nid='last'", "command"},
			{"empty command", valid + "\n[[checks]]\nid='last'\ncommand=[]", "command"},
			{"blank executable", valid + "\n[[checks]]\nid='last'\ncommand=[' ']", "command"},
			{"wrong command type", valid + "\n[[checks]]\nid='last'\ncommand='private value'", "check 3: command must be an array of strings"},
			{"nul in argument", valid + "\n[[checks]]\nid='last'\ncommand=['x',\"\\u0000\"]", "command"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				root := consumerRoot(t)
				manifest(t, root, tc.input)
				invalid(t, root, tc.diagnostic, "plan", "--format", "json")
			})
		}
	})

	nestedConsumer := func(t *testing.T) (string, string) {
		t.Helper()
		outer := consumerRoot(t)
		inner := filepath.Join(outer, "inner")
		if err := os.Mkdir(inner, 0700); err != nil {
			t.Fatal(err)
		}
		manifest(t, outer, valid)
		return outer, inner
	}

	t.Run("root selection", func(t *testing.T) {
		outer, inner := nestedConsumer(t)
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

	t.Run("dangling Git symlink", func(t *testing.T) {
		outer, inner := nestedConsumer(t)
		manifest(t, inner, valid)
		target := filepath.Join(inner, "gitdir")
		if err := os.Symlink(target, filepath.Join(inner, ".git")); err != nil {
			t.Fatal(err)
		}
		invalid(t, inner, ".git must resolve to a regular file or directory", "plan", "--format=json")
		if got := decode(t, run(t, inner, 0, "plan", "--root=..", "--format=json")); got.Root != outer {
			t.Fatalf("explicit root selected %q, want %q", got.Root, outer)
		}
		if err := os.Mkdir(target, 0700); err != nil {
			t.Fatal(err)
		}
		if got := decode(t, run(t, inner, 0, "plan", "--format=json")); got.Root != inner {
			t.Fatalf("crossed restored Git boundary: %s", got.Root)
		}
	})

	t.Run("named pipe as Git boundary", func(t *testing.T) {
		_, inner := nestedConsumer(t)
		manifest(t, inner, valid)
		if err := syscall.Mkfifo(filepath.Join(inner, ".git"), 0600); err != nil {
			t.Fatal(err)
		}
		invalid(t, inner, ".git must resolve to a regular file or directory", "plan", "--format=json")
	})

	t.Run("no inheritance across worktrees", func(t *testing.T) {
		_, worktree := nestedConsumer(t)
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
			{[]string{"verify", "extra", "--format=json"}, "command"},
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
		cmd := exec.Command(cli, "plan", "--format=human")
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
		cmd := exec.Command(cli, "--version", "--format=json")
		cmd.Dir = t.TempDir()
		cmd.Stdout = writer
		var exit *exec.ExitError
		if err := cmd.Run(); !errors.As(err, &exit) || exit.ExitCode() != 4 {
			t.Fatalf("want write failure exit 4, got %v", err)
		}
	})
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS(filepath.Join("../../testdata", name))); err != nil {
		t.Fatal(err)
	}
	git(t, root, "init", "-q")
	git(t, root, "add", ".")
	commitConsumer(t, root)
	return root
}

func readFixture(t *testing.T, root, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
