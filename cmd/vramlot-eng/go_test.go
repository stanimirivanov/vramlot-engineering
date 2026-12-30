package main_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGoProvider(t *testing.T) {
	isolateGit(t)
	cli := installCLI(t)
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOTOOLCHAIN", "local")
	t.Setenv("GOWORK", "off")
	t.Setenv("GOFLAGS", "")
	for _, entry := range []struct{ name, suffix string }{{"recursive", `, "./..."`}, {"single", `, "."`}, {"implicit", ""}} {
		t.Run(entry.name, func(t *testing.T) {
			root := fixture(t, "platform")
			declaration := readFixture(t, root, "engineering.toml")
			const args = `"test", "-json", "-count=1"`
			if !strings.Contains(declaration, args+`, "./..."]`) {
				t.Fatal("missing recursive unit command")
			}
			manifest(t, root, strings.Replace(declaration, args+`, "./..."`, args+entry.suffix, 1))
			// Allow a cold cache to compile net/http and its dependencies.
			out, _ := invokeWithin(t, 3*time.Minute, cli, root, 0, "verify", "--format=json")
			r := decode(t, out)
			if r.Scope != "full" || r.Summary.Passed != 3 || len(r.Checks) != 3 || r.Checks[0].ID != "unit" || r.Checks[1].ID != "vet" || r.Checks[2].ID != "build" {
				t.Fatal(out)
			}
			report := r.Checks[0].Tests
			if report == nil || report.Source != "example.invalid/platform" || report.Total != 1 || report.Passed != 1 || len(report.Results) != 1 ||
				report.Results[0].Name != "TestResources" || report.Results[0].Status != "passed" {
				t.Fatal(out)
			}
		})
	}

	suite := readFixture(t, "../../testdata/platform", "main_test.go")
	for _, tc := range []struct {
		name, content, status string
		code, native          int
		child                 bool
	}{
		{"wrong package", strings.Replace(suite, "TestResources", "TestUnrelated", 1), "missing", 3, 0, true},
		{"empty", "package main\n", "missing", 3, 0, false},
		{"skipped", strings.Replace(suite, "first :=", "t.Skip(\"private-reason\")\nfirst :=", 1), "skipped", 3, 0, false},
		{"assertion", strings.Replace(suite, "resource-001", "private-wrong-id", 1), "failed", 1, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := fixture(t, "platform")
			path := filepath.Join(root, "main_test.go")
			if tc.child {
				child := filepath.Join(root, "child")
				if err := os.Mkdir(child, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(child, "child_test.go"), []byte("package child\nimport \"testing\"\nfunc TestResources(t *testing.T) {}\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(path, []byte(tc.content), 0600); err != nil {
				t.Fatal(err)
			}
			out, diag := invoke(t, cli, root, tc.code, "check", "unit", "--format=json")
			r := decode(t, out)
			if r.Scope != "focused" || r.ExitCode != tc.code || len(r.Checks) != 1 || r.Checks[0].ExitCode == nil || *r.Checks[0].ExitCode != tc.native ||
				strings.Contains(out+diag, "private-") || strings.Contains(out+diag, "TestUnrelated") {
				t.Fatal(out)
			}
			report := r.Checks[0].Tests
			if report == nil || len(report.Results) != 1 || report.Results[0].Status != tc.status ||
				tc.code == 3 && r.Summary.Incomplete != 1 || tc.code == 1 && r.Summary.Failed != 1 {
				t.Fatal(out)
			}
		})
	}
	t.Run("child claims the declared module path", func(t *testing.T) {
		root := fixture(t, "platform")
		if err := os.Mkdir(filepath.Join(root, "platform"), 0700); err != nil {
			t.Fatal(err)
		}
		for name, content := range map[string]string{
			"go.mod":                 "module example.invalid\n\ngo 1.24.0\n",
			"main_test.go":           "package main\n",
			"platform/child_test.go": "package platform\nimport \"testing\"\nfunc TestResources(t *testing.T) {}\n",
		} {
			if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
		}
		out, _ := invoke(t, cli, root, 3, "check", "unit", "--format=json")
		check := decode(t, out).Checks[0]
		if check.ExitCode == nil || *check.ExitCode != 0 || check.Tests != nil || !strings.Contains(check.Message, "go.mod") {
			t.Fatal(out)
		}
	})
	t.Run("child failure preserves root evidence", func(t *testing.T) {
		root := fixture(t, "platform")
		child := filepath.Join(root, "child")
		if err := os.Mkdir(child, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(child, "child_test.go"), []byte("package child\nimport \"testing\"\nfunc TestResources(t *testing.T) { t.Fatal(\"private-child\") }\n"), 0600); err != nil {
			t.Fatal(err)
		}
		out, diag := invoke(t, cli, root, 1, "check", "unit", "--format=json")
		check := decode(t, out).Checks[0]
		if check.ExitCode == nil || *check.ExitCode != 1 || check.Tests == nil || check.Tests.Passed != 1 || !strings.Contains(out, `"failedChildTests":1`) || strings.Contains(out+diag, "private-child") {
			t.Fatal(out)
		}
	})
	t.Run("truncated after passing test", func(t *testing.T) {
		root := fixture(t, "platform")
		cmd := exec.Command("go", "test", "-json", "-count=1", "./...")
		cmd.Dir = root
		events, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		last := strings.LastIndex(strings.TrimSuffix(string(events), "\n"), "\n")
		if last < 0 || !strings.Contains(string(events[last:]), "\"pass\"") {
			t.Fatalf("missing final package pass: %s", events)
		}
		bin := t.TempDir()
		t.Setenv("REAL_GO", cmd.Path)
		t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
		replay := "#!/bin/sh\nif [ \"$1\" = version ]; then exec \"$REAL_GO\" version; fi\ncat <<'EOF'\n" + string(events[:last+1]) + "EOF\n"
		if err := os.WriteFile(filepath.Join(bin, "go"), []byte(replay), 0700); err != nil {
			t.Fatal(err)
		}
		out, _ := invoke(t, cli, root, 3, "check", "unit", "--format=json")
		r := decode(t, out)
		if r.Summary.Incomplete != 1 || r.Checks[0].ExitCode == nil || *r.Checks[0].ExitCode != 0 || r.Checks[0].Tests != nil {
			t.Fatal(out)
		}
	})
}
