package verify

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"time"

	"github.com/stanimirivanov/vramlot-engineering/internal/recordjson"
)

// Verdict retains the independently observed process exit even if the
// submitted report cannot be read. An unstarted executor has no exit.
type Verdict struct {
	Trial            bool     `json:"trial,omitempty"`
	HarnessFailure   bool     `json:"harnessFailure,omitempty"`
	Requirement      string   `json:"requirement,omitempty"`
	Complete         bool     `json:"complete"`
	Reason           string   `json:"reason"`
	Detail           string   `json:"detail"`
	Consumer         string   `json:"consumer,omitempty"`
	Target           string   `json:"target,omitempty"`
	LocalCommand     string   `json:"localCommand,omitempty"`
	Revision         string   `json:"revision,omitempty"`
	BaselineRevision string   `json:"baselineRevision,omitempty"`
	LocalExit        *int     `json:"localExit,omitempty"`
	Executor         *Tool    `json:"executor,omitempty"`
	Evaluator        *Tool    `json:"evaluator,omitempty"`
	Exception        string   `json:"exception,omitempty"`
	Excluded         []string `json:"excluded,omitempty"`
}

func (v *Verdict) block(reason, detail string) *Verdict {
	v.Reason, v.Detail = reason, detail
	return v
}

func outside(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && !filepath.IsLocal(rel)
}

func (pin selection) valid() bool {
	return pin.Target == "linux/amd64" && versionLabel.MatchString(pin.Version) && checksum.MatchString(pin.SHA256)
}

func (pin selection) matches(tool *Tool) bool {
	return tool != nil && pin.valid() && runtime.GOOS == "linux" && runtime.GOARCH == "amd64" &&
		pin.Version == tool.Version && pin.SHA256 == tool.SHA256
}

func (pin selection) declaredBy(root string) bool {
	want := pin.Version + " " + pin.Target + " " + pin.SHA256 + "\n"
	path := filepath.Join(root, "engineering.pin")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != int64(len(want)) {
		return false
	}
	data, err := os.ReadFile(path)
	return err == nil && string(data) == want
}

// Accept runs in its own reviewer-selected process. The caller must protect
// the review directory, toolchain and decision provenance from the candidate.
func Accept(ctx context.Context, root, review, version string, schema int, trial bool) *Verdict {
	v := &Verdict{Trial: trial}
	root, err := findRoot(root)
	if err != nil {
		return v.block("root", "cannot resolve the submission")
	}
	dir, err := findRoot(review)
	if err != nil || !outside(root, dir) {
		return v.block("authority", "select a review directory outside the submission")
	}
	var run observedRun
	if !recordjson.Read(filepath.Join(dir, "observation.json"), &run, false) || run.SchemaVersion != 1 {
		return v.block("observation", "missing or malformed controller observation")
	}
	v.LocalExit, v.Revision, v.Executor, v.Consumer = run.ExitCode, run.Revision, run.Executor, run.Consumer
	v.LocalCommand, v.Target = run.Command, runtime.GOOS+"/"+runtime.GOARCH
	self, err := os.Executable()
	if err != nil || !outside(root, self) {
		return v.block("authority", "evaluator must be selected outside the submission")
	}
	bytes, err := os.ReadFile("/proc/self/exe")
	if err != nil {
		return v.block("authority", "cannot identify running evaluator")
	}
	v.Evaluator = &Tool{Path: self, Version: version, SHA256: digest(bytes)}
	var a authority
	if !recordjson.Read(filepath.Join(dir, "authority.json"), &a, false) || a.SchemaVersion != 1 || a.Consumer == "" ||
		a.Consumer != run.Consumer || strings.TrimSpace(a.Owner) == "" || a.BaselineRevision == "" {
		return v.block("authority", "missing or incompatible external approval")
	}
	v.BaselineRevision = a.BaselineRevision
	defer func() { v.Exception = a.Exception.describe(run.Revision, v.Requirement, time.Now()) }()
	if !a.Evaluator.matches(v.Evaluator) || !trial && !a.Qualification.qualifies(v.Evaluator.SHA256) {
		return v.block("qualification", "evaluator lacks independent qualification for these bytes")
	}
	expected := a.Executor
	if change := a.ExecutorChange; change != nil {
		if !change.approved(a, run.Revision) {
			return v.block("approval", "executor change needs independent qualification and approval for this revision")
		}
		expected = change.Pin
	}
	if !expected.matches(run.Executor) || !filepath.IsAbs(run.Executor.Path) || !expected.declaredBy(root) {
		return v.block("executor", "consumer pin and observed executor must match approval")
	}
	if sum, err := fileDigest(ctx, run.Executor.Path, make([]byte, 32<<10)); err != nil || sum != run.Executor.SHA256 {
		return v.block("executor", "executor file is missing or changed")
	}
	baseline := v.inventory(dir, a, run)
	if baseline == nil {
		return v
	}
	if run.ExitCode == nil {
		return v.block("local-exit", "observer did not record a successful process")
	}
	if run.Command != "verify" {
		return v.block("scope", "observer did not request full verification")
	}
	var r Report
	if !recordjson.Read(filepath.Join(dir, "report.json"), &r, true) {
		return v.block("malformed", "missing or malformed execution report")
	}
	p, err := LoadPlan(root)
	if err != nil {
		return v.block("plan", "cannot read submitted declaration")
	}
	if r.Inputs == nil || run.Revision == "" || r.Inputs.Revision != run.Revision {
		return v.block("revision", "report is for a different or missing revision")
	}
	if r.Command != "verify" || r.Scope != "full" {
		return v.block("scope", "report does not cover a full verify run")
	}
	if r.SchemaVersion != schema || r.ManifestSchema != p.Schema || r.EngineeringVersion != run.Executor.Version || r.Root != root ||
		r.ExitCode != *run.ExitCode || r.Acceptance != nil || r.Provider != nil || r.Snapshot != nil {
		return v.block("report", "incompatible or contradictory execution metadata")
	}
	if *run.ExitCode != 0 {
		for _, expected := range baseline.Checks {
			for _, outcome := range r.Checks {
				if outcome.ID == expected.ID && outcome.Status != passed {
					detail := fmt.Sprintf("local verification did not pass %q", expected.ID)
					for _, test := range expected.RequiredTests {
						if outcome.Tests == nil {
							break
						}
						for _, result := range outcome.Tests.Results {
							if result.Name == test && result.Status != passed {
								detail += fmt.Sprintf(" (test %q)", test)
							}
						}
					}
					return v.block("local-exit", detail)
				}
			}
		}
		return v.block("local-exit", "observer recorded a nonzero process exit")
	}
	if r.Message != "" {
		return v.block("report", "unexpected diagnostic on a passing run")
	}
	ids := map[string]bool{}
	for _, c := range p.Checks {
		ids[c.ID] = true
	}
	for _, expected := range baseline.Checks {
		if !ids[expected.ID] {
			v.Requirement = expected.ID
			return v.block("missing-check", fmt.Sprintf("submitted plan omits %q", expected.ID))
		}
	}
	if !reflect.DeepEqual(p.Checks, baseline.Checks) || !reflect.DeepEqual(r.Plan, p.Describe()) {
		return v.block("command", "plan, commands or required tests differ from inventory")
	}
	if !reflect.DeepEqual(p.Provider, baseline.Provider) {
		return v.block("provider", "provider selection differs from inventory")
	}
	if err := p.prepare(); err != nil {
		v.HarnessFailure = true
		return v.block("harness", err.Error())
	}
	// Check the trusted controller's Git identity before running metadata
	// probes. No declared consumer check or candidate evaluator is invoked.
	git, err := executable(ctx, exec.Command("git"))
	if err != nil || !outside(root, git.Path) || !sameExecutable(git, run.Git) {
		return v.block("tool", "Git does not match the independent observation")
	}
	observed := p.observe(ctx)
	if observed.HarnessFailure {
		v.HarnessFailure = true
		return v.block("harness", "cannot prepare Git metadata probe")
	}
	if observed.Revision != run.Revision {
		return v.block("revision", "current checkout revision differs from observation")
	}
	if !reflect.DeepEqual(run.Git, observed.Git) {
		return v.block("tool", "Git version differs from the observed version")
	}
	snapshot := Snapshot{Root: root, ManifestSHA256: observed.ManifestSHA256, SourceSHA256: observed.SourceSHA256}
	if needsProvider(p.Checks) {
		observed.Provider = p.ProviderStatus(ctx)
		snapshot.ProviderSHA256 = observed.Provider.SHA256
		if !observed.Provider.Ready() || !reflect.DeepEqual(observed.Provider, r.Inputs.Provider) {
			return v.block("provider", "provider is unavailable or its identity changed")
		}
	}
	if run.Snapshot == nil || *run.Snapshot != snapshot || len(observed.Issues) > 0 || !reflect.DeepEqual(observed, r.Inputs) {
		return v.block("inputs", "working inputs, manifest, plan or tool evidence changed")
	}
	return v.reconcile(ctx, p, run, r)
}

func sameExecutable(a, b *Tool) bool {
	return a != nil && b != nil && a.SHA256 == b.SHA256 && a.Path == b.Path
}

func (v *Verdict) reconcile(ctx context.Context, p *Plan, run observedRun, r Report) *Verdict {
	if len(r.Checks) != len(p.Checks) {
		return v.block("outcomes", "expected one outcome per required check")
	}
	for i, c := range p.Checks {
		o := r.Checks[i]
		if o.ID != c.ID || o.Status != passed || o.ExitCode == nil || *o.ExitCode != 0 || o.Signal != 0 || o.DurationMS < 0 || o.CleanupUnconfirmed || o.OutputIncomplete || o.Message != "" {
			return v.block("outcomes", fmt.Sprintf("expected one complete pass for %q", c.ID))
		}
		tool := run.Tools[c.Command[0]]
		direct, err := executable(ctx, exec.Command(c.Command[0]))
		if err != nil || tool.missing(c.Command[0]) || !sameExecutable(tool, direct) || !reflect.DeepEqual(tool, o.Tool) {
			return v.block("tool", fmt.Sprintf("native tool differs for %q", c.ID))
		}
		if len(c.RequiredTests) == 0 && o.Tests != nil || c.testGap(o.Tests, 0) != "" {
			return v.block("tests", fmt.Sprintf("required tests are missing or inconsistent for %q", c.ID))
		}
	}
	if r.Summary == nil || *r.Summary != (Summary{Total: len(p.Checks), Passed: len(p.Checks)}) {
		return v.block("summary", "check counts contradict the inventory")
	}
	v.Complete, v.Reason, v.Detail = !v.Trial, "complete", "all applicable obligations matched"
	return v
}
