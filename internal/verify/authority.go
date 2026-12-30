package verify

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"
)

type selection struct {
	Version string `json:"version"`
	Target  string `json:"target"`
	SHA256  string `json:"sha256"`
}

type qualification struct {
	Kind            string            `json:"kind"`
	Reviewer        string            `json:"reviewer"`
	Revision        string            `json:"revision"`
	ReferenceSHA256 string            `json:"referenceSHA256"`
	CandidateSHA256 string            `json:"candidateSHA256"`
	Comparisons     map[string]string `json:"comparisons"`
}

type addition struct {
	Owner           string `json:"owner"`
	Revision        string `json:"revision"`
	InventorySHA256 string `json:"inventorySHA256"`
	WhenChanged     string `json:"whenChanged,omitempty"`
}

// An executor proposal is temporary. Keep the approved baseline and
// evaluator unchanged until the reviewed revision has been integrated.
type executorChange struct {
	Owner           string         `json:"owner"`
	Reviewer        string         `json:"reviewer"`
	Revision        string         `json:"revision"`
	Origin          string         `json:"origin"`
	Pin             selection      `json:"pin"`
	ReferenceSHA256 string         `json:"referenceSHA256"`
	Comparisons     map[string]int `json:"comparisons"`
}

func (c executorChange) approved(a authority, revision string) bool {
	return revision != "" && c.Revision == revision && strings.TrimSpace(c.Owner) != "" &&
		strings.TrimSpace(c.Reviewer) != "" && strings.TrimSpace(c.Origin) != "" &&
		c.ReferenceSHA256 == a.Evaluator.SHA256 && c.ReferenceSHA256 != c.Pin.SHA256 &&
		c.Pin.SHA256 != a.Executor.SHA256 && a.Executor.valid() &&
		reflect.DeepEqual(c.Comparisons, map[string]int{"passed": 0, "failed": 1, "incomplete": 3})
}

type exception struct {
	Requirement string    `json:"requirement"`
	Owner       string    `json:"owner"`
	Revision    string    `json:"revision"`
	Action      string    `json:"action"`
	Rationale   string    `json:"rationale"`
	Until       time.Time `json:"until"`
}

// These decisions are supplied by the reviewer, never the submitted plan.
type authority struct {
	SchemaVersion    int               `json:"schemaVersion"`
	Consumer         string            `json:"consumer"`
	Owner            string            `json:"owner"`
	BaselineRevision string            `json:"baselineRevision"`
	InventorySHA256  string            `json:"inventorySHA256"`
	Executor         selection         `json:"executor"`
	ExecutorChange   *executorChange   `json:"executorChange,omitempty"`
	Evaluator        selection         `json:"evaluator"`
	Qualification    *qualification    `json:"qualification,omitempty"`
	Conditions       map[string]string `json:"conditions,omitempty"`
	Addition         *addition         `json:"addition,omitempty"`
	Exception        *exception        `json:"exception,omitempty"`
}

type observedRun struct {
	Snapshot      *Snapshot        `json:"snapshot"`
	SchemaVersion int              `json:"schemaVersion"`
	Consumer      string           `json:"consumer"`
	Command       string           `json:"command"`
	ExitCode      *int             `json:"exitCode,omitempty"`
	Revision      string           `json:"revision"`
	Executor      *Tool            `json:"executor"`
	Git           *Tool            `json:"git"`
	Tools         map[string]*Tool `json:"tools"`
	ChangedFiles  *[]string        `json:"changedFiles,omitempty"`
}

// The owner records the independent trial, including the reasons for the
// three blocks. A checker that only counts IDs cannot qualify.
func (q *qualification) qualifies(digest string) bool {
	return q != nil && (q.Kind == "reviewedReference" || q.Kind == "approvedEvaluator") && strings.TrimSpace(q.Reviewer) != "" &&
		q.Revision != "" && checksum.MatchString(q.ReferenceSHA256) && q.ReferenceSHA256 != digest && q.CandidateSHA256 == digest &&
		reflect.DeepEqual(q.Comparisons, map[string]string{"UI": "complete", "Omission": "missing-check", "Command": "command", "Replay": "revision"})
}

func (e *exception) describe(revision, requirement string, now time.Time) string {
	if e == nil {
		return ""
	}
	if e.Owner == "" || e.Rationale == "" || e.Action == "" || e.Revision != revision || e.Requirement == "" || e.Requirement != requirement {
		return "inapplicable"
	}
	if !now.Before(e.Until) {
		return "expired"
	}
	return "manual permission for " + e.Requirement + " (" + e.Action + ")"
}

func reviewedPlan(dir, expected string) *Plan {
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		return nil
	}
	info, err = os.Lstat(filepath.Join(dir, manifestName))
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	p, err := LoadPlan(dir)
	if err != nil || p.manifestSHA256 != expected {
		return nil
	}
	return p
}

// Resolve approved changes against the external baseline, never by
// subtracting from what the candidate happened to run.
func (v *Verdict) inventory(dir string, a authority, run observedRun) *Plan {
	baseline := reviewedPlan(dir, a.InventorySHA256)
	if baseline == nil {
		v.block("baseline", "approved inventory is missing or changed")
		return nil
	}
	conditions := a.Conditions
	if conditions == nil {
		conditions = map[string]string{}
	}
	if extra := a.Addition; extra != nil {
		if extra.Revision != run.Revision || strings.TrimSpace(extra.Owner) == "" {
			v.block("approval", "inventory addition lacks approval for this revision")
			return nil
		}
		delta := reviewedPlan(filepath.Join(dir, "addition"), extra.InventorySHA256)
		if delta == nil || delta.Provider != nil {
			v.block("approval", "approved addition is missing or changes the provider")
			return nil
		}
		baseline.Checks = append(baseline.Checks, delta.Checks...)
		if baseline.validate() != nil {
			v.block("approval", "addition conflicts with the approved inventory")
			return nil
		}
		for _, c := range delta.Checks {
			if _, exists := conditions[c.ID]; exists {
				v.block("approval", "baseline trigger cannot change an addition")
				return nil
			}
			if extra.WhenChanged != "" {
				conditions[c.ID] = extra.WhenChanged
			}
		}
	}
	if len(conditions) == 0 {
		return baseline
	}
	if run.ChangedFiles == nil || !canonicalPaths(*run.ChangedFiles) {
		v.block("applicability", "required base comparison is missing or invalid")
		return nil
	}
	var required []Check
	for _, c := range baseline.Checks {
		if path, conditional := conditions[c.ID]; conditional {
			if !canonicalPaths([]string{path}) {
				v.block("applicability", "invalid trigger path")
				return nil
			}
			delete(conditions, c.ID)
			if !slices.Contains(*run.ChangedFiles, path) {
				v.Excluded = append(v.Excluded, c.ID+" excluded because "+path+" is unchanged")
				continue
			}
		}
		required = append(required, c)
	}
	baseline.Checks = required
	if len(conditions) != 0 || baseline.validate() != nil {
		v.block("applicability", "unknown trigger or inconsistent resolved checks")
		return nil
	}
	return baseline
}

func canonicalPaths(paths []string) bool {
	for _, path := range paths {
		if !filepath.IsLocal(path) || path == "." || filepath.Clean(path) != path || strings.ContainsRune(path, 0) {
			return false
		}
	}
	return true
}
