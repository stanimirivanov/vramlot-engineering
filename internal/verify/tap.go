package verify

import (
	"errors"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

const maxTestReport = 1 << 20

type TestReport struct {
	Source  string       `json:"source"`
	Total   int          `json:"total"`
	Passed  int          `json:"passed"`
	Failed  int          `json:"failed"`
	Skipped int          `json:"skipped"`
	Results []TestResult `json:"results"`
}

type TestResult struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

var nodeFile = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*\.(mjs|cjs|js)$`)
var tapDuration = regexp.MustCompile(`^# duration_ms [0-9]+(\.[0-9]+)?$`)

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
	if filepath.Base(c.Command[0]) != "node" || !nodeFile.MatchString(c.TestSource) ||
		!(slices.Equal(args, []string{"--test-reporter=tap", c.TestSource}) ||
			slices.Equal(args, []string{"--test", "--test-reporter=tap", c.TestSource}) ||
			slices.Equal(args, []string{"--test", "--test-isolation=none", "--test-reporter=tap", c.TestSource})) {
		return errors.New("testSource must match a supported Node TAP command")
	}
	return nil
}

// Accept Node's flat TAP 13 stream. A process exit or a passing file
// record is insufficient. Only names declared by the consumer may be printed.
func (c Check) readTests(output string, exit int) (*TestReport, string) {
	const malformed = "missing or inconsistent Node TAP report"
	if !strings.HasPrefix(output, "TAP version 13\n") || !strings.HasSuffix(output, "\n") {
		return nil, malformed
	}
	report := &TestReport{Source: c.TestSource}
	status := make(map[string]string)
	lines := strings.Split(strings.TrimSuffix(output, "\n"), "\n")[1:]
	for len(lines) > 0 && strings.HasPrefix(lines[0], "# Subtest: ") {
		name := strings.TrimPrefix(lines[0], "# Subtest: ")
		if len(lines) < 2 || name == "" || status[name] != "" {
			return nil, malformed
		}
		report.Total++
		result := lines[1]
		label := strconv.Itoa(report.Total) + " - " + name
		switch {
		case result == "ok "+label:
			status[name] = passed
			report.Passed++
		case result == "not ok "+label:
			status[name] = failed
			report.Failed++
		case strings.HasPrefix(result, "ok "+label+" # SKIP"), strings.HasPrefix(result, "ok "+label+" # TODO"), strings.HasPrefix(result, "not ok "+label+" # TODO"):
			status[name] = "skipped"
			report.Skipped++
		default:
			return nil, malformed
		}
		lines = lines[2:]
		// Node's indented diagnostic block may contain assertion values.
		if len(lines) > 0 && lines[0] == "  ---" {
			lines = lines[1:]
			for len(lines) > 0 && lines[0] != "  ..." {
				if !strings.HasPrefix(lines[0], "  ") {
					return nil, malformed
				}
				lines = lines[1:]
			}
			if len(lines) == 0 {
				return nil, malformed
			}
			lines = lines[1:]
		}
	}
	if len(lines) != 9 || lines[0] != "1.."+strconv.Itoa(report.Total) ||
		lines[1] != "# tests "+strconv.Itoa(report.Total) || lines[2] != "# suites 0" ||
		lines[3] != "# pass "+strconv.Itoa(report.Passed) || lines[4] != "# fail "+strconv.Itoa(report.Failed) ||
		lines[5] != "# cancelled 0" || lines[6] != "# skipped "+strconv.Itoa(report.Skipped) ||
		lines[7] != "# todo 0" || !tapDuration.MatchString(lines[8]) {
		return nil, malformed
	}
	for _, name := range c.RequiredTests {
		state := status[name]
		if state == "" {
			state = "missing"
		}
		report.Results = append(report.Results, TestResult{Name: name, Status: state})
	}
	return report, c.testGap(report, exit)
}
