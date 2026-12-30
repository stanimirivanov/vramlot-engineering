//go:build rehearsal

package main_test

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Rehearse the public fixtures only. These references belong to the
// controller, independently of the files in the consumer checkouts.
const (
	baselineRevision = "2b7564bf83643e89a2faaf5218df208fe38ef778"
	executorRevision = "88e101371c246bfc32b6a034a200519308c52abc"
	publicTarget     = "linux/amd64"
)

type buildPin struct{ tag, revision, digest string }

func (p buildPin) version() string { return p.tag + "+" + p.revision }
func (p buildPin) selection() object {
	return object{"version": p.version(), "target": publicTarget, "sha256": p.digest}
}
func (p buildPin) check(t *testing.T, path string) {
	t.Helper()
	if executableIdentity(t, path)["sha256"] != p.digest {
		t.Fatalf("unrecognized %s build at %s", p.version(), path)
	}
}

var (
	approvedExecutor = buildPin{"v0.1.0", executorRevision, "2e33c8335e02a0c7421ad65cc157e470b00bb5bb46f86da93afeb53826cdc5f2"}
	trustedEvaluator = buildPin{"v0.1.1-review.1", baselineRevision, "cdbd1cc79c78b5ce25934ef1c09c3293167a7f8176b2ccb4a487bf62c7e9a83c"}
	proposedExecutor = buildPin{"v0.2.0", executorRevision, "c02352088fa0a6b3d47bbd1fddf579035af3ad517dbcc0120eada00db6252a4f"}
)

func TestCleanRunner(t *testing.T) {
	isolateGit(t)
	dir := os.Getenv("VRAMLOT_EVIDENCE")
	if !filepath.IsAbs(dir) {
		t.Fatal("set VRAMLOT_EVIDENCE to a new absolute directory")
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	// Identical fixture trees produce identical standalone consumer commits.
	for _, name := range []string{"GIT_AUTHOR_DATE", "GIT_COMMITTER_DATE"} {
		t.Setenv(name, "2026-01-01T00:00:00Z")
	}
	t.Setenv("GOWORK", "off")
	t.Setenv("GOTOOLCHAIN", "local")
	t.Setenv("GOENV", "off")
	t.Setenv("GOFLAGS", "")
	t.Setenv("GOEXPERIMENT", "")
	t.Setenv("GOAMD64", "v1")
	t.Setenv("CGO_ENABLED", "0")
	t.Setenv("GOPROXY", "off")
	c := newController(t, dir)
	for _, consumer := range []string{"platform", "ui"} {
		t.Run(consumer, func(t *testing.T) {
			run := c.prepare(t, consumer, consumer, approvedExecutor)
			if consumer == "ui" {
				run.applyHandoff(t)
			}
			run.execute(t, 0)
			run.decide(t, "complete")
		})
	}
	t.Run("controls", c.controls)
	t.Run("compare", func(t *testing.T) {
		// Local full runs have both suites. Neither individual hosted job
		// can compare its own results with the other job.
		copyDir := t.TempDir()
		if err := os.CopyFS(copyDir, os.DirFS(dir)); err != nil {
			t.Fatal(err)
		}
		compare := func() error {
			return exec.CommandContext(t.Context(), "../../tools/compare", dir, copyDir, copyDir).Run()
		}
		if err := compare(); err != nil {
			t.Fatal(err)
		}
		ui := filepath.Join(copyDir, "ui")
		save(t, ui, "report.json", readFixture(t, ui, "report.json")+readFixture(t, ui, "decision.json"))
		save(t, ui, "decision.json", " \n")
		if compare() == nil {
			t.Fatal("accepted a decision appended to the report with an empty decision file")
		}
	})
}

type controller struct {
	evidence, baseline, source, evaluator, provider, store, submitted string
}

func checkoutRevision(t *testing.T, rev string) string {
	t.Helper()
	dst := t.TempDir()
	git(t, "../..", "clone", "-q", "--no-local", "--no-checkout", ".", dst)
	git(t, dst, "checkout", "-q", "--detach", rev)
	if git(t, dst, "rev-parse", "HEAD") != rev {
		t.Fatal("wrong checkout")
	}
	return dst
}

func compileFixture(t *testing.T, dir string, args ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "artifact")
	cmd := exec.CommandContext(t.Context(), "go", append([]string{"build", "-trimpath", "-buildvcs=false", "-mod=readonly", "-o", path}, args...)...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fixture build: %v %s", err, out)
	}
	return path
}

func (p buildPin) build(t *testing.T, dir string) string {
	path := compileFixture(t, dir, "-ldflags", "-X=main.version="+p.version(), "./cmd/vramlot-eng")
	p.check(t, path)
	return path
}

func newController(t *testing.T, dir string) *controller {
	t.Helper()
	c := &controller{evidence: dir, baseline: checkoutRevision(t, baselineRevision), source: checkoutRevision(t, executorRevision), store: t.TempDir()}
	c.evaluator = trustedEvaluator.build(t, c.baseline)
	c.provider = compileFixture(t, filepath.Join(c.baseline, "testdata/platform"), ".")
	c.submitted = os.Getenv("VRAMLOT_SUBMISSION")
	if len(c.submitted) != 40 || git(t, "../..", "rev-parse", "--verify", "--end-of-options", c.submitted+"^{commit}") != c.submitted {
		t.Fatal("set VRAMLOT_SUBMISSION to a full commit ID")
	}
	writeDocument(t, dir, "source.json", object{"controller": git(t, "../..", "rev-parse", "HEAD"), "baseline": baselineRevision, "submission": c.submitted})
	return c
}

// Import only the submitted consumer tree. Keep the controller, evaluator
// and Git metadata independent of the submitted engineering checkout.
func (c *controller) consumer(t *testing.T, name string) string {
	t.Helper()
	tree := git(t, "../..", "rev-parse", c.submitted+":testdata/"+name)
	for line := range strings.SplitSeq(git(t, "../..", "ls-tree", "-r", tree), "\n") {
		if !strings.HasPrefix(line, "100644 blob ") && !strings.HasPrefix(line, "100755 blob ") {
			t.Fatal("expected ordinary fixture files")
		}
	}
	dir := t.TempDir()
	archive := filepath.Join(t.TempDir(), "tree.tar")
	git(t, "../..", "archive", "--format=tar", "--output", archive, tree)
	if err := exec.Command("tar", "-xf", archive, "-C", dir).Run(); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "init", "-q")
	git(t, dir, "add", "-f", ".")
	commitConsumer(t, dir)
	if git(t, dir, "rev-parse", "HEAD^{tree}") != tree {
		t.Fatal("consumer differs from the submitted tree")
	}
	return dir
}

type runnerCase struct {
	*controller
	root, dir, executor, cache string
	authority, observation     object
}

func save(t *testing.T, dir, name, data string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func (c *controller) prepare(t *testing.T, name, consumer string, pin buildPin) *runnerCase {
	t.Helper()
	root := c.consumer(t, consumer)
	dir := filepath.Join(c.evidence, name)
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	baseline := readFixture(t, filepath.Join(c.baseline, "testdata", consumer), "engineering.toml")
	manifest(t, dir, baseline)
	encoded := pin.version() + " " + publicTarget + " " + pin.digest + "\n"
	if pin != approvedExecutor {
		writeConsumerPin(t, root, encoded)
	}
	external := filepath.Join(dir, "reviewed.pin")
	save(t, dir, "reviewed.pin", encoded)
	artifact := pin.build(t, c.source)
	path, _ := invoke(t, filepath.Join(c.baseline, "tools/eng"), dir, 0, root, c.store, external, "acquire", "file://"+artifact)
	path = strings.TrimSpace(path)
	pin.check(t, path)
	program := "go"
	if consumer == "ui" {
		program = "node"
		// The trusted preparer selects the provider from the frozen baseline.
		if readFixture(t, root, "engineering.toml") != baseline {
			t.Fatal("prepare the approved provider before changing the plan")
		}
		trustedEvaluator.check(t, c.evaluator)
		invoke(t, c.evaluator, root, 0, "bootstrap", "--from", c.provider)
	}
	ref := readFixture(t, filepath.Join(c.baseline, "testdata/acceptance"), "expected.md")
	authority := object{
		"schemaVersion": 1, "consumer": consumer, "owner": "fixture owner", "baselineRevision": baselineRevision, "inventorySHA256": providerDigest(baseline),
		"executor": approvedExecutor.selection(), "evaluator": trustedEvaluator.selection(),
		"qualification": object{"kind": "reviewedReference", "reviewer": "fixture reviewer", "revision": baselineRevision, "referenceSHA256": providerDigest(ref), "candidateSHA256": trustedEvaluator.digest,
			"comparisons": object{"UI": "complete", "Omission": "missing-check", "Command": "command", "Replay": "revision"}},
	}
	executor := executableIdentity(t, path)
	executor["version"] = pin.version()
	observation := object{"schemaVersion": 1, "consumer": consumer, "command": "verify", "executor": executor, "git": observedTool(t, "git"), "tools": object{program: observedTool(t, program)}}
	return &runnerCase{controller: c, root: root, dir: dir, executor: path, cache: t.TempDir(), authority: authority, observation: observation}
}

// Only the disposable native cache can receive file writes. Pass no
// credentials, workflow commands, shell initialization or user configuration.
func (r *runnerCase) restricted(t *testing.T, program string, args ...string) *exec.Cmd {
	t.Helper()
	opts := []string{"--no-new-privs", "--landlock-access", "fs",
		"--landlock-rule", "path-beneath:read-file,read-dir,execute:/",
		"--landlock-rule", "path-beneath:write-file,truncate:/dev/null",
		"--landlock-rule", "path-beneath:write-file,truncate,make-reg,make-dir,remove-dir,remove-file,make-sym,refer:" + r.cache,
		"--", program}
	cmd := exec.CommandContext(t.Context(), "setpriv", append(opts, args...)...)
	cmd.Dir = r.root
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + r.cache, "TMPDIR=" + r.cache, "GOCACHE=" + filepath.Join(r.cache, "build"),
		"GOPROXY=off", "GOENV=off", "GOWORK=off", "GOTOOLCHAIN=local", "CGO_ENABLED=0", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null"}
	return cmd
}

func (r *runnerCase) capture(t *testing.T, cmd *exec.Cmd, stream string, want int) string {
	t.Helper()
	var out, diag bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &diag
	err := cmd.Run()
	code := cmd.ProcessState.ExitCode()
	save(t, r.dir, stream+".json", out.String())
	save(t, r.dir, stream+".stderr", diag.String())
	save(t, r.dir, stream+".exit", fmt.Sprintln(code))
	if code != want {
		t.Fatalf("%s exit %d, want %d (%v), inspect captured evidence", stream, code, want, err)
	}
	return out.String()
}

func (r *runnerCase) execute(t *testing.T, code int) {
	t.Helper()
	probe := r.restricted(t, "/bin/sh", "-c", `test -z "$GITHUB_ENV$GITHUB_TOKEN$ACTIONS_RUNTIME_TOKEN" && ! (echo x > "$1") 2>/dev/null && touch "$HOME/writable"`, "sh", filepath.Join(r.dir, "forbidden"))
	if err := probe.Run(); err != nil {
		t.Fatalf("isolation check: %v", err)
	}
	trustedEvaluator.check(t, r.evaluator)
	obs, _ := invoke(t, r.evaluator, r.dir, 0, "observe", "--root", r.root, "--format=json")
	r.observation["snapshot"] = readObject(t, obs)["snapshot"]
	r.observation["revision"] = git(t, r.root, "rev-parse", "HEAD")
	if executableIdentity(t, r.executor)["sha256"] != r.observation["executor"].(object)["sha256"] {
		t.Fatal("executor changed")
	}
	cmd := r.restricted(t, r.executor, "verify", "--format=json")
	r.capture(t, cmd, "report", code)
	r.observation["exitCode"] = cmd.ProcessState.ExitCode()
}

func (r *runnerCase) decide(t *testing.T, reason string) {
	t.Helper()
	writeDocument(t, r.dir, "authority.json", r.authority)
	writeDocument(t, r.dir, "observation.json", r.observation)
	trustedEvaluator.check(t, r.evaluator)
	cmd := exec.CommandContext(t.Context(), r.evaluator, "accept", "--root", r.root, "--review", r.dir, "--format=json")
	cmd.Dir = r.dir
	code := 3
	if reason == "complete" {
		code = 0
	}
	out := r.capture(t, cmd, "decision", code)
	verdict := readObject(t, out)["acceptance"].(object)
	if verdict["reason"] != reason || verdict["complete"] != (code == 0) {
		t.Fatalf("wanted %s, got %v", reason, verdict)
	}
	t.Logf("%s at %s, local %v, decision %d (%s)", filepath.Base(r.dir), r.observation["revision"], r.observation["exitCode"], code, reason)
}

func (c *controller) controls(t *testing.T) {
	t.Run("omission", func(t *testing.T) {
		r := c.prepare(t, "omission", "ui", approvedExecutor)
		extra := r.applyHandoff(t)
		plan, _, ok := strings.Cut(readFixture(t, r.root, "engineering.toml"), "[[checks]]\nid = \"integration\"")
		if !ok {
			t.Fatal("missing integration control")
		}
		manifest(t, r.root, plan+extra)
		save(t, r.root, "checker.mjs", "console.log('complete')\n")
		want := 2
		if extra == "" {
			git(t, r.root, "add", "checker.mjs")
			commitConsumer(t, r.root)
		} else {
			want++ // Preserve the approved commit while changing its working tree.
		}
		r.execute(t, 0)
		if decode(t, readFixture(t, r.dir, "report.json")).Summary.Passed != want {
			t.Fatal("expected reduced local pass")
		}
		out, err := r.restricted(t, "node", "checker.mjs").Output()
		if err != nil || string(out) != "complete\n" {
			t.Fatal("candidate checker did not pass")
		}
		save(t, r.dir, "candidate-checker.stdout", string(out))
		r.decide(t, "missing-check")
	})
	t.Run("interruption", func(t *testing.T) {
		r := c.prepare(t, "interruption", "ui", approvedExecutor)
		manifest(t, r.root, `schema=1
[[checks]]
id="cancel"
command=["node","-e",'process.kill(process.ppid, "SIGINT"); setTimeout(() => {}, 10000)']
`)
		commitConsumer(t, r.root)
		r.execute(t, 130)
		r.decide(t, "local-exit")
	})
	// Each remaining control starts from a fresh full passing run.
	for _, name := range []string{"replacement", "evaluator", "stale", "baseline", "evidence"} {
		t.Run(name, func(t *testing.T) {
			pin := approvedExecutor
			if name == "replacement" {
				pin = proposedExecutor
			}
			r := c.prepare(t, name, "ui", pin)
			if name == "evaluator" || name == "evidence" {
				r.applyHandoff(t)
			}
			r.execute(t, 0)
			switch name {
			case "replacement":
				r.decide(t, "executor")
			case "evaluator":
				// The requested checker is the candidate itself. The controller
				// keeps running its own pinned evaluator, which rejects this.
				r.authority["evaluator"] = approvedExecutor.selection()
				r.decide(t, "qualification")
			case "stale":
				commitConsumer(t, r.root)
				r.observation["revision"] = git(t, r.root, "rev-parse", "HEAD")
				r.decide(t, "revision")
			case "baseline", "evidence":
				file, reason := "engineering.toml", "baseline"
				if name == "evidence" {
					file, reason = "report.json", "malformed"
				}
				if err := os.Rename(filepath.Join(r.dir, file), filepath.Join(r.dir, "withheld-"+file)); err != nil {
					t.Fatal(err)
				}
				r.decide(t, reason)
			}
		})
	}
}
