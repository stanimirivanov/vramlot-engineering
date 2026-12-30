package verify

import (
	"regexp"
	"strconv"
	"strings"
)

var nodeFile = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*\.(mjs|cjs|js)$`)
var tapDuration = regexp.MustCompile(`^# duration_ms [0-9]+(\.[0-9]+)?$`)

// Accept Node's flat TAP 13 stream. A process exit or a passing file
// record is insufficient. Only names declared by the consumer may be printed.
func (c Check) readTAP(output string, exit int) (*TestReport, string) {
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
	return c.requiredResults(report, status, exit)
}
