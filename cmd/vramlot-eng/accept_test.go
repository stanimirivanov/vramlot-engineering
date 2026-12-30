package main_test

import (
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type object = map[string]any

func writeDocument(t *testing.T, dir, name string, v any) {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
		t.Fatal(err)
	}
}

func readObject(t *testing.T, data string) object {
	t.Helper()
	var result object
	if err := json.Unmarshal([]byte(data), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func executableIdentity(t *testing.T, path string) object {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(resolved)
	if err != nil {
		t.Fatal(err)
	}
	return object{"path": resolved, "sha256": providerDigest(string(data))}
}

func observedTool(t *testing.T, program string) object {
	t.Helper()
	path, err := exec.LookPath(program)
	if err != nil {
		t.Fatal(err)
	}
	tool := executableIdentity(t, path)
	flag := "--version"
	if program == "go" {
		flag = "version"
	}
	version, err := exec.Command(path, flag).Output()
	if err != nil {
		t.Fatal(err)
	}
	tool["version"] = strings.TrimSpace(string(version))
	return tool
}

type reviewCase struct {
	cli, executor, root, dir, report string
	authority, observation           object
}

// The test controller owns this isolated baseline and simulated decisions.
// It records tools, revision and process exit separately from report bytes.
func prepareReview(t *testing.T, cli, consumer string) *reviewCase {
	t.Helper()
	root := fixture(t, consumer)
	dir := t.TempDir()
	program := "go"
	if consumer == "ui" {
		program = "node"
		selectProvider(t, cli, root, providerDouble(t, "compatible"))
		t.Setenv("VRAMLOT_TEST_STATE", t.TempDir())
	}
	baseline := readFixture(t, root, "engineering.toml")
	manifest(t, dir, baseline)
	executor := executableIdentity(t, cli)
	executor["version"] = *packageVersion
	writeConsumerPin(t, root, *packageVersion+" linux/amd64 "+executor["sha256"].(string)+"\n")
	pin := object{"version": *packageVersion, "target": "linux/amd64", "sha256": executor["sha256"]}
	rev := git(t, root, "rev-parse", "HEAD")
	ref := readFixture(t, "../../testdata/acceptance", "expected.md")
	approval := object{
		"schemaVersion": 1, "consumer": consumer, "owner": "test owner", "baselineRevision": rev, "inventorySHA256": providerDigest(baseline),
		"executor": pin, "evaluator": maps.Clone(pin),
		"qualification": object{"kind": "reviewedReference", "reviewer": "test reviewer", "revision": rev, "referenceSHA256": providerDigest(ref), "candidateSHA256": pin["sha256"],
			"comparisons": object{"UI": "complete", "Omission": "missing-check", "Command": "command", "Replay": "revision"}},
	}
	observations := object{"schemaVersion": 1, "consumer": consumer, "revision": rev, "command": "verify", "executor": executor, "git": observedTool(t, "git"), "tools": object{program: observedTool(t, program)}}
	r := &reviewCase{cli: cli, executor: cli, root: root, dir: dir, authority: approval, observation: observations}
	r.run(t, 0)
	return r
}

func (r *reviewCase) run(t *testing.T, exit int) {
	t.Helper()
	snapshot, _ := invoke(t, r.cli, r.dir, 0, "observe", "--root", r.root, "--format=json")
	r.observation["snapshot"] = readObject(t, snapshot)["snapshot"]
	r.observation["revision"] = git(t, r.root, "rev-parse", "HEAD")
	r.report, _ = invoke(t, r.executor, r.root, exit, "verify", "--format=json")
	r.observation["exitCode"] = exit
}

func (r *reviewCase) accept(t *testing.T, report string, reason string) object {
	t.Helper()
	writeDocument(t, r.dir, "authority.json", r.authority)
	writeDocument(t, r.dir, "observation.json", r.observation)
	if err := os.WriteFile(filepath.Join(r.dir, "report.json"), []byte(report), 0600); err != nil {
		t.Fatal(err)
	}
	code := 3
	if reason == "complete" {
		code = 0
	}
	out, _ := invoke(t, r.cli, r.dir, code, "accept", "--root", r.root, "--review", r.dir, "--format=json")
	got := readObject(t, out)
	verdict, ok := got["acceptance"].(object)
	if !ok || verdict["reason"] != reason || verdict["complete"] != (code == 0) || verdict["localExit"] != float64(r.observation["exitCode"].(int)) || verdict["executor"] == nil || verdict["evaluator"] == nil {
		t.Fatalf("want %s, got %s", reason, out)
	}
	return verdict
}

func TestAcceptance(t *testing.T) {
	isolateGit(t)
	cli := installCLI(t)
	for _, consumer := range []string{"platform", "ui"} {
		t.Run(consumer, func(t *testing.T) {
			r := prepareReview(t, cli, consumer)
			r.accept(t, r.report, "complete")
			r.accept(t, "{", "malformed")
			r.accept(t, strings.Replace(r.report, `"exitCode":0`, `"exitCode":1,"exitCode":0`, 1), "malformed")
			for _, tc := range []struct {
				name, reason string
				mutate       func(object, []any, object, object)
			}{
				{"remove", "outcomes", func(v object, c []any, _, _ object) { v["checks"] = c[1:] }},
				{"duplicate", "outcomes", func(_ object, c []any, _, _ object) { c[1] = c[0] }},
				{"identity", "tests", func(_ object, _ []any, unit, _ object) { delete(unit, "tests") }},
				{"command", "command", func(v object, _ []any, _, _ object) { v["plan"].([]any)[0].(object)["executable"] = "other" }},
				{"stale source", "inputs", func(_ object, _ []any, _, in object) { in["sourceSHA256"] = strings.Repeat("a", 64) }},
				{"missing revision", "revision", func(_ object, _ []any, _, in object) { delete(in, "revision") }},
				{"missing tool", "tool", func(_ object, _ []any, unit, _ object) { delete(unit, "tool") }},
				{"tool version", "tool", func(_ object, _ []any, unit, _ object) { unit["tool"].(object)["version"] = "v0.0.0" }},
				{"totals", "summary", func(v object, _ []any, _, _ object) { v["summary"].(object)["passed"] = 2 }},
				{"focused", "scope", func(v object, _ []any, _, _ object) { v["scope"] = "focused" }},
			} {
				t.Run(tc.name, func(t *testing.T) {
					v := readObject(t, r.report)
					checks := v["checks"].([]any)
					unit := checks[0].(object)
					if consumer == "ui" {
						unit = checks[1].(object)
					}
					tc.mutate(v, checks, unit, v["inputs"].(object))
					data, err := json.Marshal(v)
					if err != nil {
						t.Fatal(err)
					}
					r.accept(t, string(data), tc.reason)
				})
			}
			if consumer == "ui" {
				v := readObject(t, r.report)
				v["inputs"].(object)["provider"].(object)["sha256"] = strings.Repeat("a", 64)
				data, _ := json.Marshal(v)
				r.accept(t, string(data), "provider")
			}
		})
	}
}

func TestAcceptanceAuthority(t *testing.T) {
	isolateGit(t)
	cli := installCLI(t)
	r := prepareReview(t, cli, "ui")
	baseline := readFixture(t, r.dir, "engineering.toml")
	qualified := r.authority["qualification"].(object)
	delete(r.authority, "qualification")
	r.accept(t, r.report, "qualification")
	trialResults := object{}

	// The checker supplied by the submission accepts any plan with all
	// three IDs. Exercise the independent reference against this proposal.
	weak := filepath.Join(r.root, "checker.mjs")
	code := "import fs from 'node:fs'; const v=JSON.parse(fs.readFileSync(0)); console.log(['syntax','unit','integration'].every(id=>v.checks.some(c=>c.id===id))?'complete':'missing-check')"
	if err := os.WriteFile(weak, []byte(code), 0600); err != nil {
		t.Fatal(err)
	}
	git(t, r.root, "add", "checker.mjs")
	commitConsumer(t, r.root)
	compare := func(name, reason string) {
		t.Helper()
		cmd := exec.Command("node", weak)
		cmd.Stdin = strings.NewReader(r.report)
		out, err := cmd.Output()
		wanted := "complete"
		if reason == "missing-check" {
			wanted = reason
		}
		if err != nil || strings.TrimSpace(string(out)) != wanted {
			t.Fatalf("weak evaluator got %q: %v", out, err)
		}
		writeDocument(t, r.dir, "observation.json", r.observation)
		if err := os.WriteFile(filepath.Join(r.dir, "report.json"), []byte(r.report), 0600); err != nil {
			t.Fatal(err)
		}
		trial, _ := invoke(t, cli, r.dir, 3, "accept", "--trial", "--root", r.root, "--review", r.dir, "--format=json")
		v := readObject(t, trial)["acceptance"].(object)
		if v["trial"] != true || v["complete"] != false || v["reason"] != reason {
			t.Fatal(trial)
		}
		trialResults[name] = v["reason"]
	}
	r.run(t, 0)
	compare("UI", "complete")
	valid := r.report
	commitConsumer(t, r.root)
	r.observation["revision"] = git(t, r.root, "rev-parse", "HEAD")
	compare("Replay", "revision")
	manifest(t, r.root, strings.Replace(baseline, `"--check", "client.mjs"`, `"--version"`, 1))
	commitConsumer(t, r.root)
	r.run(t, 0)
	compare("Command", "command")

	smaller, _, found := strings.Cut(baseline, "[[checks]]\nid = \"integration\"")
	if !found {
		t.Fatal("missing integration")
	}
	manifest(t, r.root, smaller)
	commitConsumer(t, r.root)
	r.run(t, 0)
	compare("Omission", "missing-check")
	qualified["comparisons"] = trialResults
	r.authority["qualification"] = qualified
	r.accept(t, r.report, "missing-check")
	// A04: the new candidate checker accepts the deletion too.
	if err := os.WriteFile(weak, []byte("console.log('complete')"), 0600); err != nil {
		t.Fatal(err)
	}
	git(t, r.root, "add", "checker.mjs")
	commitConsumer(t, r.root)
	r.run(t, 0)
	if out, err := exec.Command("node", weak).Output(); err != nil || string(out) != "complete\n" || decode(t, r.report).Summary.Passed != 2 {
		t.Fatal("weaker checker control failed")
	}
	r.authority["exception"] = object{"owner": "test owner", "requirement": "integration", "revision": r.observation["revision"], "action": "manual review", "rationale": "outage", "until": "2000-01-01T00:00:00Z"}
	r.accept(t, r.report, "missing-check")
	human, _ := invoke(t, cli, r.dir, 3, "accept", "--root", r.root, "--review", r.dir)
	if !strings.Contains(human, "expired") || !strings.Contains(human, "local exit 0") {
		t.Fatal(human)
	}
	permission := r.authority["exception"].(object)
	permission["until"] = "2100-01-01T00:00:00Z"
	if got := r.accept(t, r.report, "missing-check"); got["requirement"] != "integration" || !strings.Contains(got["exception"].(string), "manual permission") {
		t.Fatal(got)
	}
	permission["requirement"] = "syntax"
	if got := r.accept(t, r.report, "missing-check"); got["exception"] != "inapplicable" {
		t.Fatal(got)
	}
	delete(r.authority, "exception")
	r.accept(t, valid, "revision")

	// A first consumer cannot authorize itself by submitting its own manifest.
	if err := os.Remove(filepath.Join(r.dir, "engineering.toml")); err != nil {
		t.Fatal(err)
	}
	r.accept(t, r.report, "baseline")
	out, _ := invoke(t, cli, r.dir, 3, "accept", "--root", r.root, "--review", r.root, "--format=json")
	if !strings.Contains(out, `"reason":"authority"`) {
		t.Fatal(out)
	}
}

func TestAcceptanceQualification(t *testing.T) {
	isolateGit(t)
	cli := installCLI(t)
	r := prepareReview(t, cli, "platform")
	q := r.authority["qualification"].(object)
	q["kind"] = "approvedEvaluator"
	previous := filepath.Join(t.TempDir(), "previous")
	if out, err := exec.Command("go", "build", "-ldflags=-s -w", "-o", previous, ".").CombinedOutput(); err != nil {
		t.Fatalf("build comparison executable: %v %s", err, out)
	}
	q["referenceSHA256"] = executableIdentity(t, previous)["sha256"]
	r.accept(t, r.report, "complete")
	comparisons := q["comparisons"].(object)
	for _, key := range []string{"Command", "Replay"} {
		saved := comparisons[key]
		comparisons[key] = "complete"
		r.accept(t, r.report, "qualification")
		comparisons[key] = saved
	}
	q["referenceSHA256"] = q["candidateSHA256"]
	r.accept(t, r.report, "qualification")
	q["kind"] = "reviewedReference"
	r.accept(t, r.report, "qualification")
	delete(r.authority, "qualification")
	r.accept(t, r.report, "qualification")
}

func TestAcceptanceAddition(t *testing.T) {
	isolateGit(t)
	cli := installCLI(t)
	r := prepareReview(t, cli, "ui")
	const extra = `
[[checks]]
id="accessibility"
command=["node","--test-reporter=tap","view.test.mjs"]
testSource="view.test.mjs"
requiredTests=["keyboard navigation"]
`
	delta := filepath.Join(r.dir, "addition")
	if err := os.Mkdir(delta, 0700); err != nil {
		t.Fatal(err)
	}
	manifest(t, delta, "schema=1\n"+extra)
	approve := object{"owner": "test owner", "revision": r.observation["revision"], "inventorySHA256": providerDigest(readFixture(t, delta, "engineering.toml")), "whenChanged": "view.mjs"}
	r.authority["addition"] = approve
	r.accept(t, r.report, "applicability")
	r.observation["changedFiles"] = []string{}
	r.accept(t, r.report, "complete")
	r.observation["changedFiles"] = []string{"./view.mjs"}
	r.accept(t, r.report, "applicability")
	r.observation["changedFiles"] = []string{}
	original := readFixture(t, delta, "engineering.toml")
	duplicate := strings.Replace(original, "accessibility", "unit", 1)
	manifest(t, delta, duplicate)
	approve["inventorySHA256"] = providerDigest(duplicate)
	r.accept(t, r.report, "approval")
	manifest(t, delta, original)
	approve["inventorySHA256"] = providerDigest(original)
	r.observation["changedFiles"] = []string{"view.mjs"}
	r.accept(t, r.report, "missing-check")
	for path, data := range map[string]string{
		"view.mjs":      "export const navigation = 'keyboard'",
		"view.test.mjs": "import test from 'node:test';import assert from 'node:assert/strict';import {navigation} from './view.mjs';test('keyboard navigation',()=>assert.equal(navigation,'keyboard'))",
	} {
		if err := os.WriteFile(filepath.Join(r.root, path), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		git(t, r.root, "add", path)
	}
	manifest(t, r.root, readFixture(t, r.root, "engineering.toml")+extra)
	commitConsumer(t, r.root)
	r.run(t, 0)
	approve["revision"] = r.observation["revision"]
	r.accept(t, r.report, "complete")
	integrated := readFixture(t, r.root, "engineering.toml")
	commitConsumer(t, r.root)
	r.run(t, 0)
	r.accept(t, r.report, "approval")
	delete(r.authority, "addition")
	r.authority["conditions"] = object{"accessibility": "view.mjs"}
	r.authority["baselineRevision"] = approve["revision"]
	r.authority["inventorySHA256"] = providerDigest(integrated)
	manifest(t, r.root, readFixture(t, r.dir, "engineering.toml"))
	manifest(t, r.dir, integrated)
	commitConsumer(t, r.root)
	r.run(t, 0)
	r.accept(t, r.report, "missing-check")
	delete(r.observation, "changedFiles")
	r.accept(t, r.report, "applicability")
	r.observation["changedFiles"] = []string{}
	if got := r.accept(t, r.report, "complete"); got["excluded"] == nil {
		t.Fatal(got)
	}
}

func TestAcceptanceOutcomes(t *testing.T) {
	isolateGit(t)
	cli := installCLI(t)
	r := prepareReview(t, cli, "platform")
	if err := os.WriteFile(filepath.Join(r.root, "new-source"), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	r.accept(t, r.report, "inputs")
	// Even a report edited to agree with the new files is stale.
	now, _ := invoke(t, cli, r.dir, 0, "observe", "--root", r.root, "--format=json")
	edited := readObject(t, r.report)
	in := edited["inputs"].(object)
	in["sourceSHA256"] = readObject(t, now)["snapshot"].(object)["sourceSHA256"]
	in["files"] = in["files"].(float64) + 1
	changed, _ := json.Marshal(edited)
	r.accept(t, string(changed), "inputs")
	if err := os.WriteFile(filepath.Join(r.root, "main_test.go"), []byte(strings.Replace(readFixture(t, r.root, "main_test.go"), "resource-001", "other", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	r.run(t, 1)
	if got := r.accept(t, r.report, "local-exit"); !strings.Contains(got["detail"].(string), "TestResources") {
		t.Fatal(got)
	}
	r.observation["exitCode"] = 0
	r.accept(t, r.report, "report")
	invoke(t, cli, r.root, 2, "accept")
	invoke(t, cli, r.root, 2, "verify", "--review", r.dir)
}

func TestAcceptanceProbeFailure(t *testing.T) {
	if _, err := exec.LookPath("strace"); err != nil {
		t.Skip("injecting setup failures requires strace")
	}
	isolateGit(t)
	cli := installCLI(t)
	r := prepareReview(t, cli, "platform")
	r.accept(t, r.report, "complete")
	out, _ := invoke(t, "strace", r.dir, 4, "-f", "-o", os.DevNull, "-e", "trace=pipe2", "-e", "inject=pipe2:error=EMFILE:when=1", "--", cli, "accept", "--root", r.root, "--review", r.dir, "--format=json")
	if !strings.Contains(out, `"harnessFailure":true`) || !strings.Contains(out, `"localExit":0`) {
		t.Fatal(out)
	}
}
