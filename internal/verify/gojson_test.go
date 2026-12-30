package verify

import (
	"strings"
	"testing"
)

func TestGoPackageEvents(t *testing.T) {
	c := Check{TestSource: "root", RequiredTests: []string{"TestOne"}, Command: []string{"go", "test", "-json", "-count=1", "./..."}}
	const start = `{"Action":"start","Package":"root"}` + "\n"
	const run = `{"Action":"run","Package":"root","Test":"TestOne"}` + "\n"
	const pass = `{"Action":"pass","Package":"root","Test":"TestOne"}` + "\n"
	const done = `{"Action":"pass","Package":"root"}` + "\n"
	const complete = start + run + pass + done
	child := func(s string) string { return strings.ReplaceAll(s, "root", "root/child") }
	interleaved := start + run + child(start+run) + pass + done + child(pass+done)
	if report, gap := c.readTests(interleaved, 0); gap != "" || report.Total != 1 || report.Passed != 1 {
		t.Fatalf("interleaved packages: %+v %s", report, gap)
	}
	for name, events := range map[string]string{
		"missing package":       child(complete),
		"child still running":   child(start+run) + complete,
		"unpaired pass":         start + pass + done,
		"unpaired run":          start + run + done,
		"duplicate result":      start + run + pass + pass + done,
		"duplicate action":      start + run + strings.Replace(pass, `"pass"`, `"skip","Action":"pass"`, 1) + done,
		"case alias":            start + run + strings.Replace(pass, `"root"`, `"root/child","package":"root"`, 1) + done,
		"duplicate package":     complete + complete,
		"contradictory package": start + run + pass + strings.Replace(done, "pass", "fail", 1),
		"malformed":             start + "{\n" + run + pass + done,
		"partial last line":     strings.TrimSuffix(complete, "\n"),
		"skipped child":         complete + child(start+run+strings.Replace(pass, "pass", "skip", 1)+done),
	} {
		t.Run(name, func(t *testing.T) {
			if _, gap := c.readTests(events, 0); gap == "" {
				t.Fatal("accepted inconsistent test events")
			}
		})
	}
}
