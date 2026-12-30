package verify

import (
	"encoding/json"
	"os"
	"strings"

	"golang.org/x/mod/modfile"
	"golang.org/x/mod/module"
)

func (c Check) recursiveGoTests() bool {
	return len(c.Command) == 5 && c.goTests() && c.Command[4] == "./..."
}

// A child can claim the required import path if the module is renamed.
// Check the source at execution, keeping plan inspection offline.
func (c Check) goSourceGap() string {
	const gap = "testSource must match the checkout root module in go.mod"
	info, err := os.Lstat("go.mod")
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return gap
	}
	data, err := os.ReadFile("go.mod")
	if err != nil || modfile.ModulePath(data) != c.TestSource {
		return gap
	}
	return ""
}

type goEvent struct {
	Action, Package, Test string
}

// Decoding straight into a struct would silently accept a second Action
// or a case variant of Package. Ignore diagnostics, never ambiguous evidence.
func (e *goEvent) decode(line string) bool {
	d := json.NewDecoder(strings.NewReader(line))
	if first, err := d.Token(); err != nil || first != json.Delim('{') {
		return false
	}
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return false
		}
		var field *string
		switch key {
		case "Action":
			field = &e.Action
		case "Package":
			field = &e.Package
		case "Test":
			field = &e.Test
		default:
			name, ok := key.(string)
			var ignore json.RawMessage
			if !ok || strings.EqualFold(name, "Action") || strings.EqualFold(name, "Package") || strings.EqualFold(name, "Test") || d.Decode(&ignore) != nil {
				return false
			}
			continue
		}
		if *field != "" || d.Decode(field) != nil || *field == "" {
			return false
		}
	}
	end, err := d.Token()
	return err == nil && end == json.Delim('}') && d.InputOffset() == int64(len(line)) && e.Action != "" && module.CheckImportPath(e.Package) == nil
}

const (
	running = "running"
	paused  = "paused"
	skipped = "skipped"
)

type packageRun struct {
	results map[string]string
	done    bool
}

// Recursive runs can interleave packages. Keep their test lifetimes separate
// and wait for every package to finish before crediting the requested one.
func (c Check) readGoTests(output string, exit int) (*TestReport, string) {
	const malformed = "missing or inconsistent Go JSON report"
	if !strings.HasSuffix(output, "\n") {
		return nil, malformed
	}
	packages := make(map[string]*packageRun)
	for line := range strings.SplitSeq(strings.TrimSuffix(output, "\n"), "\n") {
		var e goEvent
		if !e.decode(line) || e.Package != c.TestSource && !(c.recursiveGoTests() && strings.HasPrefix(e.Package, c.TestSource+"/")) {
			return nil, malformed
		}
		p := packages[e.Package]
		if e.Action == "start" && e.Test == "" && p == nil {
			packages[e.Package] = &packageRun{results: make(map[string]string)}
			continue
		}
		if p == nil || p.done || !p.accept(e) {
			return nil, malformed
		}
	}
	report := &TestReport{Source: c.TestSource}
	childSkipped := false
	for name, p := range packages {
		if !p.done {
			return nil, malformed
		}
		if name != c.TestSource {
			for _, state := range p.results {
				if state == failed {
					report.FailedChildTests++
				}
				childSkipped = childSkipped || state == skipped
			}
		}
	}
	if childSkipped {
		return nil, "skipped test in child Go package"
	}
	root := packages[c.TestSource]
	if root == nil {
		return nil, "required Go package missing"
	}
	for _, state := range root.results {
		report.Total++
		switch state {
		case passed:
			report.Passed++
		case failed:
			report.Failed++
		case skipped:
			report.Skipped++
		}
	}
	return c.requiredResults(report, root.results, exit)
}

func (p *packageRun) accept(e goEvent) bool {
	if e.Action == "output" {
		return e.Test == "" || p.results[e.Test] != ""
	}
	if e.Test == "" {
		hasFailure := false
		for _, state := range p.results {
			if state == running || state == paused {
				return false
			}
			hasFailure = hasFailure || state == failed
		}
		p.done = e.Action == "pass" && !hasFailure || e.Action == "fail" && hasFailure ||
			e.Action == "skip" && len(p.results) == 0
		return p.done
	}
	state := p.results[e.Test]
	switch {
	case e.Action == "run" && state == "":
		p.results[e.Test] = running
	case e.Action == "pause" && state == running:
		p.results[e.Test] = paused
	case e.Action == "cont" && state == paused:
		p.results[e.Test] = running
	case e.Action == "pass" && state == running:
		p.results[e.Test] = passed
	case e.Action == "fail" && state == running:
		p.results[e.Test] = failed
	case e.Action == "skip" && state == running:
		p.results[e.Test] = skipped
	default:
		return false
	}
	return true
}
