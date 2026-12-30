package main_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type artifact struct{ path, version, digest, pin string }

func buildArtifact(t *testing.T, version string) artifact {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "vramlot-eng")
	if out, err := exec.Command("go", "build", "-trimpath", "-buildvcs=false", "-ldflags", "-X=main.version="+version, "-o", path, ".").CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v %s", err, out)
	}
	sum := executableIdentity(t, path)["sha256"].(string)
	pin := filepath.Join(dir, "reviewed.pin")
	if err := os.WriteFile(pin, []byte(version+" linux/amd64 "+sum+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return artifact{path, version, sum, pin}
}

func pinExecutor(t *testing.T, root string, a artifact) {
	t.Helper()
	writeConsumerPin(t, root, readFixture(t, filepath.Dir(a.pin), "reviewed.pin"))
}

func writeConsumerPin(t *testing.T, root, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, "engineering.pin"), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	git(t, root, "add", "engineering.pin")
	commitConsumer(t, root)
}

func launcher(t *testing.T) string {
	t.Helper()
	script, err := filepath.Abs("../../tools/eng")
	if err != nil {
		t.Fatal(err)
	}
	return script
}

func TestAcquisition(t *testing.T) {
	isolateGit(t)
	script := launcher(t)
	old, next := buildArtifact(t, "v1.0.0"), buildArtifact(t, "v1.1.0")
	platform, ui := fixture(t, "platform"), fixture(t, "ui")
	parent := t.TempDir()
	if err := os.Rename(platform, filepath.Join(parent, "platform")); err != nil {
		t.Fatal(err)
	}
	platform = filepath.Join(parent, "platform")
	pinExecutor(t, platform, old)
	pinExecutor(t, ui, old)
	store := t.TempDir()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/old":
			http.ServeFile(w, r, old.path)
		case "/next":
			http.ServeFile(w, r, next.path)
		default:
			fmt.Fprint(w, "corrupt")
		}
	}))
	defer server.Close()
	t.Setenv("NO_PROXY", "127.0.0.1")
	t.Setenv("no_proxy", "127.0.0.1")
	args := func(root string, a artifact, cmd ...string) []string {
		return append([]string{root, store, a.pin}, cmd...)
	}
	call := func(root string, a artifact, code int, cmd ...string) string {
		t.Helper()
		out, diag := invoke(t, script, store, code, args(root, a, cmd...)...)
		if code != 0 && diag == "" {
			t.Fatal("missing diagnostic")
		}
		return out + diag
	}
	version := func(root string, a artifact) {
		t.Helper()
		if got := call(root, a, 0, "run", "--version"); strings.TrimSpace(got) != "vramlot-eng "+a.version {
			t.Fatal(got)
		}
	}
	installed := filepath.Join(store, old.digest)
	call(platform, old, 0, "acquire", server.URL+"/old")
	before, err := os.Stat(installed)
	if err != nil {
		t.Fatal(err)
	}
	call(platform, old, 0, "acquire", server.URL+"/corrupt")
	after, err := os.Stat(installed)
	if err != nil || !os.SameFile(before, after) {
		t.Fatal("B02 replaced installed file")
	}
	version(platform, old)
	version(ui, old)
	t.Run("resolve exact checkout", func(t *testing.T) {
		sibling := platform + "\n"
		if err := os.Mkdir(sibling, 0700); err != nil {
			t.Fatal(err)
		}
		if msg := call(sibling, old, 3, "run", "--version"); !strings.Contains(msg, "engineering.pin") {
			t.Fatal(msg)
		}
	})
	t.Run("B10 B11 connection denied", func(t *testing.T) {
		trace, err := exec.LookPath("strace")
		if err != nil {
			t.Skip("requires strace")
		}
		deny := func(dir string, exit int, command ...string) string {
			t.Helper()
			argv := []string{"-f", "-qq", "-e", "trace=connect", "-e", "inject=connect:error=ENETUNREACH", script, ui, dir, old.pin}
			out, diag := invoke(t, trace, store, exit, append(argv, command...)...)
			return out + diag
		}
		deny(store, 0, "acquire", server.URL+"/old")
		if out := deny(store, 0, "run", "plan"); !strings.Contains(out, "integration") {
			t.Fatal(out)
		}
		empty := t.TempDir()
		if out := deny(empty, 3, "acquire", server.URL+"/old"); !strings.Contains(out, "ENETUNREACH") || !strings.Contains(out, "connectivity") {
			t.Fatal(out)
		}
		if files, err := os.ReadDir(empty); err != nil || len(files) != 0 {
			t.Fatal("partial offline install")
		}
	})
	t.Run("B13 no provider", func(t *testing.T) {
		out, diag := invoke(t, script, store, 3, args(ui, old, "run", "doctor", "--format=json")...)
		if decode(t, out).Provider.Status != "missing" || git(t, ui, "status", "--porcelain", "--ignored") != "" {
			t.Fatal(out, diag)
		}
	})
	// B12. No ancestor, environment variable or executable name selects the pin.
	t.Setenv("VRAMLOT_ENG", old.path)
	wrong := t.TempDir()
	t.Setenv("WRONG_PATH_CALLED", filepath.Join(wrong, "called"))
	if err := os.WriteFile(filepath.Join(wrong, "vramlot-eng"), []byte("#!/bin/sh\ntouch \"$WRONG_PATH_CALLED\"\nexec \"$VRAMLOT_ENG\" \"$@\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", wrong+":"+os.Getenv("PATH"))
	if err := os.WriteFile(filepath.Join(parent, "engineering.pin"), []byte("conflict"), 0600); err != nil {
		t.Fatal(err)
	}
	manifest(t, parent, "invalid parent")
	pinExecutor(t, platform, next)
	if msg := call(platform, old, 3, "run", "--version"); !strings.Contains(msg, "differs") {
		t.Fatal(msg)
	}
	if msg := call(platform, next, 3, "acquire", server.URL+"/corrupt"); !strings.Contains(msg, "mismatch") {
		t.Fatal(msg)
	}
	if msg := call(platform, next, 3, "run", "--version"); !strings.Contains(msg, "missing pinned") {
		t.Fatal(msg)
	}
	version(ui, old)
	call(platform, next, 0, "acquire", server.URL+"/next")
	t.Run("B03 B04 B14 simultaneous consumers", func(t *testing.T) {
		done := make(chan error, 2)
		launch := func(root string, a artifact) {
			out, err := exec.CommandContext(t.Context(), script, args(root, a, "run", "plan", "--format=json")...).CombinedOutput()
			if err != nil || !strings.Contains(string(out), `"engineeringVersion":"`+a.version+`"`) {
				done <- fmt.Errorf("wrong plan for %s: %v %s", root, err, out)
				return
			}
			done <- nil
		}
		go launch(ui, old)
		go launch(platform, next)
		for range 2 {
			if err := <-done; err != nil {
				t.Error(err)
			}
		}
	})
	newPath := filepath.Join(store, next.digest)
	if err := os.Remove(newPath); err != nil {
		t.Fatal(err)
	}
	if msg := call(platform, next, 3, "run", "--version"); !strings.Contains(msg, "missing pinned") {
		t.Fatal("B07+B08", msg)
	}
	call(platform, next, 0, "acquire", server.URL+"/next")
	if err := os.Chmod(newPath, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newPath, []byte("changed"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, op := range [][]string{{"run", "--version"}, {"acquire", server.URL + "/next"}} {
		if msg := call(platform, next, 3, op...); !strings.Contains(msg, "mismatch") {
			t.Fatal(msg)
		}
	}
	if readFixture(t, store, next.digest) != "changed" {
		t.Fatal("replaced altered bytes")
	}
	if err := os.Remove(filepath.Join(platform, "engineering.pin")); err != nil {
		t.Fatal(err)
	}
	if msg := call(platform, old, 3, "run", "--version"); !strings.Contains(msg, "engineering.pin") {
		t.Fatal("B09", msg)
	}
	pinExecutor(t, platform, old)
	version(platform, old)
	version(ui, old)
	out, _ := invoke(t, script, store, 0, args(platform, old, "run", "verify", "--format=json")...)
	if got := decode(t, out); got.Summary.Passed != 3 || got.EngineeringVersion != old.version {
		t.Fatal("B05 rollback", out)
	}
	if _, err := os.Lstat(os.Getenv("WRONG_PATH_CALLED")); !os.IsNotExist(err) {
		t.Fatal("PATH fallback ran")
	}
}

// Compare both local reports on a reviewer-controlled input. The executor
// under review never evaluates its own report or provides the decision.
func compareExecutors(t *testing.T, reference, candidate string) object {
	t.Helper()
	outcomes := object{}
	for _, trial := range []struct {
		command, status string
		exit            int
	}{{"/bin/true", "passed", 0}, {"/bin/false", "failed", 1}, {"./absent", "incomplete", 3}} {
		root := t.TempDir()
		manifest(t, root, fmt.Sprintf("schema=1\n[[checks]]\nid='control'\ncommand=[%q]\n", trial.command))
		commitConsumer(t, root)
		var original response
		for i, cli := range []string{reference, candidate} {
			out, _ := invoke(t, cli, root, trial.exit, "verify", "--format=json")
			got := decode(t, out)
			if got.ExitCode != trial.exit || len(got.Checks) != 1 || got.Checks[0].ID != "control" || got.Checks[0].Status != trial.status {
				t.Fatal(out)
			}
			if i == 0 {
				original = got
				continue
			}
			got.EngineeringVersion = original.EngineeringVersion
			if !reflect.DeepEqual(got, original) {
				t.Fatalf("different reports for %s", trial.status)
			}
			outcomes[trial.status] = got.ExitCode
		}
	}
	return outcomes
}

func TestExecutorChange(t *testing.T) {
	isolateGit(t)
	evaluator := installCLI(t)
	r := prepareReview(t, evaluator, "platform")
	next := buildArtifact(t, "v1.1.0")
	pinExecutor(t, r.root, next)
	store := t.TempDir()
	script := launcher(t)
	path, _ := invoke(t, script, store, 0, r.root, store, next.pin, "acquire", "file://"+next.path)
	installed := strings.TrimSpace(path)
	executor := executableIdentity(t, installed)
	executor["version"] = next.version
	r.observation["executor"] = executor
	r.executor = installed
	r.run(t, 0)
	r.accept(t, r.report, "executor")
	results := compareExecutors(t, evaluator, installed)
	proposal := object{
		"owner": "", "reviewer": "fixture reviewer", "revision": r.observation["revision"], "origin": "isolated test build",
		"pin":             object{"version": next.version, "target": "linux/amd64", "sha256": next.digest},
		"referenceSHA256": r.authority["evaluator"].(object)["sha256"], "comparisons": results,
	}
	r.authority["executorChange"] = proposal
	r.accept(t, r.report, "approval")
	proposal["owner"] = "fixture owner"
	delete(results, "incomplete")
	r.accept(t, r.report, "approval")
	results["incomplete"] = 3
	proposal["referenceSHA256"] = next.digest
	r.accept(t, r.report, "approval")
	proposal["referenceSHA256"] = r.authority["evaluator"].(object)["sha256"]
	base := r.authority["executor"].(object)
	base["target"] = "wrong"
	r.accept(t, r.report, "approval")
	base["target"] = "linux/amd64"
	r.accept(t, r.report, "complete")
	commitConsumer(t, r.root)
	r.run(t, 0)
	r.accept(t, r.report, "approval")
}

func TestAcceptanceRequiresConsumerPin(t *testing.T) {
	isolateGit(t)
	r := prepareReview(t, installCLI(t), "platform")
	writeConsumerPin(t, r.root, "other linux/amd64 "+strings.Repeat("a", 64)+"\n")
	r.run(t, 0)
	r.accept(t, r.report, "executor")
	git(t, r.root, "rm", "-q", "engineering.pin")
	commitConsumer(t, r.root)
	r.run(t, 0)
	r.accept(t, r.report, "executor")
}
