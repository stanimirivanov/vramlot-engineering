package verify

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/mod/module"
)

const maxTestReport = 1 << 20

type TestReport struct {
	Source           string       `json:"source"`
	Total            int          `json:"total"`
	Passed           int          `json:"passed"`
	Failed           int          `json:"failed"`
	Skipped          int          `json:"skipped"`
	FailedChildTests int          `json:"failedChildTests,omitempty"`
	Results          []TestResult `json:"results"`
}

type TestResult struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

func (c Check) validateTests() error {
	seen := make(map[string]bool)
	for _, name := range c.RequiredTests {
		if name == "" || name != strings.TrimSpace(name) || strings.ContainsFunc(name, unicode.IsControl) ||
			strings.ContainsAny(name, "#\\") || name == c.TestSource || seen[name] {
			return errors.New("requiredTests must contain distinct, literal test names")
		}
		seen[name] = true
	}
	args := c.Command[1:]
	if c.goTests() {
		if module.CheckImportPath(c.TestSource) == nil && len(args) >= 3 && slices.Equal(args[:3], []string{"test", "-json", "-count=1"}) &&
			(len(args) == 3 || len(args) == 4 && (args[3] == "." || args[3] == "./...")) {
			return nil
		}
		return errors.New("testSource must name a package for a supported Go JSON command")
	}
	if filepath.Base(c.Command[0]) != "node" || !nodeFile.MatchString(c.TestSource) ||
		!(slices.Equal(args, []string{"--test-reporter=tap", c.TestSource}) ||
			slices.Equal(args, []string{"--test", "--test-reporter=tap", c.TestSource}) ||
			slices.Equal(args, []string{"--test", "--test-isolation=none", "--test-reporter=tap", c.TestSource})) {
		return errors.New("testSource must match a supported Node TAP command")
	}
	return nil
}

func (c Check) goTests() bool {
	return filepath.Base(c.Command[0]) == "go"
}

func (c Check) readTests(output string, exit int) (*TestReport, string) {
	if c.goTests() {
		return c.readGoTests(output, exit)
	}
	return c.readTAP(output, exit)
}

func (c Check) requiredResults(report *TestReport, status map[string]string, exit int) (*TestReport, string) {
	for _, name := range c.RequiredTests {
		state := status[name]
		if state == "" {
			state = "missing"
		}
		report.Results = append(report.Results, TestResult{Name: name, Status: state})
	}
	return report, c.testGap(report, exit)
}
