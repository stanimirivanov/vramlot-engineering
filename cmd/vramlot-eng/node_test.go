package main_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func fixture(t *testing.T, name string) string {
	t.Helper()
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS(filepath.Join("../../testdata", name))); err != nil {
		t.Fatal(err)
	}
	git(t, root, "init", "-q")
	git(t, root, "add", ".")
	commitConsumer(t, root)
	return root
}

func readFixture(t *testing.T, root, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestNode(t *testing.T) {
	isolateGit(t)
	cli := installCLI(t)
	// Only the installed tool, Git and Node are available to the isolated UI.
	bin := t.TempDir()
	for _, name := range []string{"git", "node"} {
		path, err := exec.LookPath(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(path, filepath.Join(bin, name)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	t.Setenv("NODE_OPTIONS", "")
	const first = "sorts the collection without changing availability"
	const second = "refuses missing values and ill-typed flags"
	for _, entry := range []string{"direct", "file"} {
		t.Run(entry, func(t *testing.T) {
			root := fixture(t, "ui")
			declaration := readFixture(t, root, "engineering.toml")
			if entry == "file" {
				declaration = strings.Replace(declaration, `"--test-reporter=tap"`, `"--test", "--test-isolation=none", "--test-reporter=tap"`, 1)
				manifest(t, root, declaration)
			}
			out, _ := invoke(t, cli, root, 0, "verify", "--format=json")
			r := decode(t, out)
			if r.Scope != "full" || r.Summary.Passed != 2 || len(r.Checks) != 2 || r.Checks[1].ID != "unit" || r.Checks[1].ExitCode == nil || *r.Checks[1].ExitCode != 0 {
				t.Fatal(out)
			}
			tests := r.Checks[1].Tests
			if tests == nil || tests.Source != "client.test.mjs" || tests.Total != 2 || tests.Passed != 2 || len(tests.Results) != 2 ||
				tests.Results[0].Name != first || tests.Results[1].Name != second || tests.Results[0].Status != "passed" || tests.Results[1].Status != "passed" {
				t.Fatal(out)
			}
			suite := readFixture(t, root, "client.test.mjs")
			file := filepath.Join(root, "client.test.mjs")
			for _, tc := range []struct {
				name, content string
				code, native  int
			}{
				{"deleted", "", 3, 1},
				{"empty", "", 3, 0},
				{"skipped", strings.Replace(suite, "test(", "test.skip(", 1), 3, 0},
				{"unrelated", strings.Replace(suite, first, "private-unrelated", 1), 3, 0},
				{"duplicate", strings.Replace(suite, second, first, 1), 3, 0},
				{"assertion", strings.Replace(suite, "assert.deepEqual(", "assert.fail('private-assertion'); assert.deepEqual(", 1), 1, 1},
			} {
				t.Run(tc.name, func(t *testing.T) {
					if tc.name == "deleted" {
						if err := os.Remove(file); err != nil {
							t.Fatal(err)
						}
					} else if err := os.WriteFile(file, []byte(tc.content), 0600); err != nil {
						t.Fatal(err)
					}
					out, diag := invoke(t, cli, root, tc.code, "check", "unit", "--format=json")
					r := decode(t, out)
					if r.Scope != "focused" || r.Summary.Total != 1 || len(r.Checks) != 1 || r.ExitCode != tc.code ||
						r.Checks[0].ExitCode == nil || *r.Checks[0].ExitCode != tc.native || strings.Contains(out+diag, "private-") {
						t.Fatal(out)
					}
					evidence := r.Checks[0].Tests
					if tc.code == 1 {
						if r.Summary.Failed != 1 || evidence == nil || evidence.Failed != 1 || evidence.Passed != 1 || evidence.Results[0].Status != "failed" {
							t.Fatal(out)
						}
					} else if r.Summary.Incomplete != 1 || r.Checks[0].Message == "" {
						t.Fatal(out)
					}
					if tc.name == "skipped" && (evidence == nil || evidence.Skipped != 1 || evidence.Results[0].Status != "skipped") {
						t.Fatal(out)
					}
					if tc.name == "unrelated" || entry == "file" && tc.name == "empty" {
						total, secondStatus := 2, "passed"
						if tc.name == "empty" {
							total, secondStatus = 1, "missing"
						}
						if evidence == nil || evidence.Total != total || evidence.Passed != total || len(evidence.Results) != 2 ||
							evidence.Results[0].Name != first || evidence.Results[0].Status != "missing" ||
							evidence.Results[1].Name != second || evidence.Results[1].Status != secondStatus {
							t.Fatal(out)
						}
					}
				})
			}
			if err := os.WriteFile(file, []byte(suite), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, "local.mjs"), []byte("import test from 'node:test'; test('local rule',()=>{});"), 0600); err != nil {
				t.Fatal(err)
			}
			manifest(t, root, declaration+`
[[checks]]
id="local"
command=["node","--test-reporter=tap","local.mjs"]
testSource="local.mjs"
requiredTests=["local rule"]
`)
			human, _ := invoke(t, cli, root, 0, "verify")
			if !strings.Contains(human, "local rule") || !strings.Contains(human, "3/3 passed") {
				t.Fatal(human)
			}
			plan, _ := invoke(t, cli, root, 0, "plan", "--format=json")
			if !strings.Contains(plan, first) || !strings.Contains(plan, "local rule") {
				t.Fatal(plan)
			}
			t.Run("directory cannot supply the source file", func(t *testing.T) {
				if err := os.Remove(file); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(file, 0700); err != nil {
					t.Fatal(err)
				}
				name := "index.js"
				if entry == "file" {
					name = "nested.test.js"
				}
				if err := os.WriteFile(filepath.Join(file, name), []byte("const test=require('node:test');test('"+first+"',()=>{});test('"+second+"',()=>{});"), 0600); err != nil {
					t.Fatal(err)
				}
				// For a directory argument Node 24 rejects the file entry,
				// while Node 26 can discover and pass the nested tests.
				args := []string{"--test-reporter=tap", "client.test.mjs"}
				if entry == "file" {
					args = append([]string{"--test", "--test-isolation=none"}, args...)
				}
				native := exec.Command("node", args...)
				native.Dir = root
				if err := native.Run(); err != nil && native.ProcessState == nil {
					t.Fatal(err)
				}
				out, _ := invoke(t, cli, root, 3, "check", "unit", "--format=json")
				r := decode(t, out)
				if r.Summary.Incomplete != 1 || r.Checks[0].ExitCode == nil || *r.Checks[0].ExitCode != native.ProcessState.ExitCode() || r.Checks[0].Tests != nil ||
					!strings.Contains(r.Checks[0].Message, "regular test source") {
					t.Fatal(out)
				}
			})
		})
	}
}

func TestNodeReportBoundaries(t *testing.T) {
	isolateGit(t)
	cli := installCLI(t)
	const prefix = "schema=1\n[[checks]]\nid='local'\ncommand=['node','--test-reporter=tap','local.mjs']\n"
	const source = "testSource='local.mjs'\n"
	const names = "requiredTests=['local']\n"
	root := consumerRoot(t)
	for _, fields := range []string{source, names, source + "requiredTests=[]", source + "requiredTests=['local','local']", source + "requiredTests=['local.mjs']", "testSource='other.mjs'\n" + names} {
		manifest(t, root, prefix+fields)
		invoke(t, cli, root, 2, "plan")
	}
	manifest(t, root, prefix+source+names)
	commitConsumer(t, root)
	t.Run("native failure while draining", func(t *testing.T) {
		program := `import {spawn} from "node:child_process"
spawn(process.execPath, ["-e", "setTimeout(()=>{},2500)"], {stdio:"inherit"}).unref()
process.exit(23)`
		if err := os.WriteFile(filepath.Join(root, "local.mjs"), []byte(program), 0600); err != nil {
			t.Fatal(err)
		}
		out, _ := invoke(t, cli, root, 3, "verify", "--format=json")
		r := decode(t, out)
		if r.Summary.Failed != 1 || !r.Checks[0].OutputIncomplete || r.Checks[0].ExitCode == nil || *r.Checks[0].ExitCode != 23 {
			t.Fatal(out)
		}
	})
	t.Run("assertion with open stderr", func(t *testing.T) {
		program := `import {spawn} from "node:child_process"
import test from "node:test"
spawn(process.execPath, ["-e", "setTimeout(()=>{},2500)"], {stdio:["ignore","ignore","inherit"]}).unref()
test("local",()=>{throw new Error("private-assertion")})`
		if err := os.WriteFile(filepath.Join(root, "local.mjs"), []byte(program), 0600); err != nil {
			t.Fatal(err)
		}
		out, diag := invoke(t, cli, root, 3, "verify", "--format=json")
		r := decode(t, out)
		if r.Summary.Failed != 1 || !r.Checks[0].OutputIncomplete || r.Checks[0].Tests == nil || r.Checks[0].Tests.Failed != 1 || strings.Contains(out+diag, "private-assertion") {
			t.Fatal(out)
		}
	})
	const tap = "TAP version 13\n# Subtest: local\nok 1 - local\n1..1\n# tests 1\n# suites 0\n# pass 1\n# fail 0\n# cancelled 0\n# skipped 0\n# todo 0\n# duration_ms 1\n"
	for name, output := range map[string]string{
		"wrong counts":     strings.Replace(tap, "# pass 1", "# pass 0", 1),
		"truncated":        strings.TrimSuffix(tap, "1\n"),
		"duplicate stream": tap + tap,
		"invalid duration": strings.Replace(tap, "duration_ms 1", "duration_ms private-diagnostic", 1),
		"oversized":        tap + strings.Repeat("x", 1<<20),
	} {
		t.Run(name, func(t *testing.T) {
			if err := os.WriteFile(filepath.Join(root, "local.mjs"), []byte("process.stdout.write("+strconv.Quote(output)+")"), 0600); err != nil {
				t.Fatal(err)
			}
			out, diag := invoke(t, cli, root, 3, "verify", "--format=json")
			if r := decode(t, out); r.Summary.Incomplete != 1 || strings.Contains(out+diag, "private-diagnostic") {
				t.Fatal(out)
			}
		})
	}
}
