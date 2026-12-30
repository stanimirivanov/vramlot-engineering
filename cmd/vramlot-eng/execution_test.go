package main_test

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestExecution(t *testing.T) {
	isolateGit(t)
	cli := installCLI(t)
	native := filepath.Join(t.TempDir(), "native")
	if out, err := exec.Command("go", "build", "-o", native, "../../testdata/consumer").CombinedOutput(); err != nil {
		t.Fatalf("build consumer: %v\n%s", err, out)
	}
	consumer := func(t *testing.T, checks string) string {
		t.Helper()
		// Keep the fixture's call log and listener coordination outside
		// the checkout. Their writes must not look like source changes.
		state := t.TempDir()
		t.Setenv("VRAMLOT_TEST_STATE", state)
		root := filepath.Join(state, "checkout")
		if err := os.Mkdir(root, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Link(native, filepath.Join(root, "native")); err != nil {
			t.Fatal(err)
		}
		manifest(t, root, "schema = 1\n"+checks)
		commitConsumer(t, root)
		return root
	}
	calls := func(t *testing.T, root, want string) {
		t.Helper()
		got, err := os.ReadFile(filepath.Join(filepath.Dir(root), "calls"))
		if err != nil || string(got) != want {
			t.Fatalf("calls = %q (%v), want %q", got, err, want)
		}
	}
	noCalls := func(t *testing.T, root string) {
		t.Helper()
		if _, err := os.Stat(filepath.Join(filepath.Dir(root), "calls")); !os.IsNotExist(err) {
			t.Fatalf("unexpected command execution: %v", err)
		}
	}

	t.Run("V01 V12 full plan and noisy streams", func(t *testing.T) {
		root := consumer(t, `[[checks]]
id = "unit"
command = ["./native", "pass", "two words", "", "$HOME", "*.go"]
[[checks]]
id = "lint"
after = "unit"
command = ["./native", "noisy", "private-argument"]
`)
		child := filepath.Join(root, "src")
		if err := os.Mkdir(child, 0700); err != nil {
			t.Fatal(err)
		}
		out, diag := invoke(t, cli, child, 0, "verify", "--format=json")
		r := decode(t, out)
		if r.Command != "verify" || r.Scope != "full" || r.Root != root || r.ExitCode != 0 ||
			r.Summary.Total != 2 || r.Summary.Passed != 2 || len(r.Checks) != 2 || strings.Contains(out, "two words") {
			t.Fatalf("unexpected report: %s", out)
		}
		for i, id := range []string{"unit", "lint"} {
			c := r.Checks[i]
			if c.ID != id || c.Status != "passed" || c.ExitCode == nil || *c.ExitCode != 0 {
				t.Fatalf("unexpected outcome: %+v", c)
			}
		}
		if !strings.Contains(diag, "stdout 32 bytes, stderr 32 bytes") || !strings.Contains(diag, "redacted") ||
			strings.Contains(out+diag, "private-argument") || strings.Contains(out+diag, "private-output") {
			t.Fatalf("expected redacted diagnostics for both streams: %q", diag)
		}
		calls(t, root, "pass|two words||$HOME|*.go\nnoisy|private-argument\n")
	})

	const mixed = `[[checks]]
id = "assertion"
command = ["./native", "fail"]
[[checks]]
id = "unit"
command = ["./native", "pass"]
`
	t.Run("V09 focused only", func(t *testing.T) {
		root := consumer(t, mixed)
		out, _ := invoke(t, cli, t.TempDir(), 0, "--root", root, "check", "unit", "--format=json")
		r := decode(t, out)
		if r.Command != "check" || r.Scope != "focused" || r.ExitCode != 0 || len(r.Plan) != 2 ||
			r.Summary.Total != 1 || r.Summary.Passed != 1 || len(r.Checks) != 1 ||
			r.Checks[0].ID != "unit" || strings.Contains(out, `"complete":true`) {
			t.Fatalf("unexpected focused report: %s", out)
		}
		calls(t, root, "pass\n")
	})

	t.Run("focused ID that looks like an option", func(t *testing.T) {
		root := consumer(t, strings.Replace(mixed, "unit", "--format=json", 1))
		human, _ := invoke(t, cli, root, 0, "check", "--", "--format=json")
		if !strings.Contains(human, `"--format=json"  passed`) || !strings.Contains(human, "check (focused)") {
			t.Errorf("unexpected focused outcome: %s", human)
		}
		calls(t, root, "pass\n")
	})

	t.Run("signal without harness interruption is incomplete", func(t *testing.T) {
		root := consumer(t, strings.Replace(mixed, "fail", "signal", 1))
		out, _ := invoke(t, cli, root, 3, "verify", "--format=json")
		r := decode(t, out)
		if len(r.Checks) != 2 || r.Checks[0].Status != "incomplete" || r.Checks[0].Signal != int(syscall.SIGKILL) ||
			r.Checks[0].ExitCode != nil || r.Checks[1].Status != "passed" {
			t.Fatalf("unexpected native signal: %s", out)
		}
	})

	t.Run("version probes share the native working directory", func(t *testing.T) {
		root := consumer(t, `[[checks]]
id = "unit"
command = ["./node", "check-root"]
`)
		if err := os.Link(native, filepath.Join(root, "node")); err != nil {
			t.Fatal(err)
		}
		subdir := filepath.Join(root, "src")
		if err := os.Mkdir(subdir, 0700); err != nil {
			t.Fatal(err)
		}
		for _, dir := range []string{subdir, t.TempDir()} {
			args := []string{"verify", "--format=json"}
			if dir != subdir {
				args = append(args, "--root", root)
			}
			out, _ := invoke(t, cli, dir, 0, args...)
			r := decode(t, out)
			if r.Summary.Passed != 1 || r.Checks[0].Tool == nil || r.Checks[0].Tool.Version != "v20.0.0" {
				t.Errorf("probe used caller's PWD from %s: %s", dir, out)
			}
		}
	})
	t.Run("PATH lookup starts at the consumer root", func(t *testing.T) {
		root := consumer(t, `[[checks]]
id = "probe"
command = ["probe", "fail"]
`)
		src, fallback := filepath.Join(root, "src"), filepath.Join(root, "fallback")
		for _, dir := range []string{src, fallback, filepath.Join(root, "bin")} {
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Link(native, filepath.Join(root, "bin", "probe")); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(fallback, "probe"), []byte("#!/bin/sh\necho fallback >> \"$VRAMLOT_TEST_STATE/calls\"\n"), 0700); err != nil {
			t.Fatal(err)
		}
		path := os.Getenv("PATH")
		t.Setenv("PATH", "./bin:"+fallback+":"+path)
		for _, dir := range []string{root, src} {
			out, _ := invoke(t, cli, dir, 3, "verify", "--format=json")
			if r := decode(t, out); len(r.Checks) != 1 || r.Checks[0].Status != "incomplete" || r.Checks[0].ExitCode != nil {
				t.Fatalf("implicit relative executable must be rejected: %s", out)
			}
		}
		invoke(t, cli, src, 3, "--root", root, "check", "probe")
		t.Setenv("PATH", filepath.Join(root, "bin")+":"+fallback+":"+path)
		invoke(t, cli, src, 1, "verify")
		calls(t, root, "fail\n")
	})

	t.Run("SIGPIPE retains native disposition", func(t *testing.T) {
		root := consumer(t, `[[checks]]
id = "pipe"
command = ["/bin/sh", "-c", "kill -PIPE $$; exit 0"]
`)
		out, _ := invoke(t, cli, root, 3, "verify", "--format=json")
		r := decode(t, out)
		if len(r.Checks) != 1 || r.Checks[0].Status != "incomplete" ||
			r.Checks[0].Signal != int(syscall.SIGPIPE) || r.Checks[0].ExitCode != nil {
			t.Fatalf("lost native SIGPIPE: %s", out)
		}
	})

	t.Run("V02 assertion preserves native exit and continues", func(t *testing.T) {
		root := consumer(t, mixed)
		out, _ := invoke(t, cli, root, 1, "verify", "--format=json")
		r := decode(t, out)
		if r.ExitCode != 1 || r.Summary.Failed != 1 || r.Summary.Passed != 1 || len(r.Checks) != 2 ||
			r.Checks[0].ID != "assertion" || r.Checks[0].Status != "failed" ||
			r.Checks[0].ExitCode == nil || *r.Checks[0].ExitCode != 23 || r.Checks[1].Status != "passed" {
			t.Fatalf("unexpected assertion report: %s", out)
		}
		calls(t, root, "fail\npass\n")
		human, _ := invoke(t, cli, root, 1, "verify")
		for _, want := range []string{"verify (full)", `"assertion"  failed`, "exit 23", `"unit"  passed`, "1/2 passed", "1 failed", "(exit 1)"} {
			if !strings.Contains(human, want) {
				t.Errorf("missing %q in %s", want, human)
			}
		}
	})

	t.Run("invalid selection runs nothing", func(t *testing.T) {
		root := consumer(t, mixed)
		for _, args := range [][]string{{"check"}, {"check", ""}, {"check", "unknown"}, {"check", "unit", "assertion"}, {"verify", "unit"}, {"check", "check", "--"}, {"plan", "--root", "check", "--"}} {
			out, _ := invoke(t, cli, root, 2, append(args, "--format=json")...)
			if r := decode(t, out); r.ExitCode != 2 || r.Message == "" || len(r.Checks) != 0 {
				t.Errorf("unexpected invalid selection: %s", out)
			}
		}
		noCalls(t, root)
	})

	t.Run("V03 V10 missing prerequisite blocks only its dependent", func(t *testing.T) {
		root := consumer(t, `[[checks]]
id = "tool"
command = ["./missing-tool"]
[[checks]]
id = "dependent"
after = "tool"
command = ["./native", "pass", "unexpected"]
`+mixed)
		out, _ := invoke(t, cli, root, 3, "verify", "--format=json")
		r := decode(t, out)
		if r.ExitCode != 3 || len(r.Checks) != 4 || r.Summary.Total != 4 || r.Summary.Incomplete != 1 ||
			r.Summary.Blocked != 1 || r.Summary.Failed != 1 || r.Summary.Passed != 1 ||
			r.Checks[0].Status != "incomplete" || r.Checks[0].ExitCode != nil || !strings.Contains(r.Checks[0].Message, "missing-tool") ||
			r.Checks[1].Status != "blocked" || r.Checks[1].ExitCode != nil || !strings.Contains(r.Checks[1].Message, "tool") {
			t.Fatalf("unexpected report: %s", out)
		}
		if _, err := os.Stat(filepath.Join(root, "missing-tool")); !os.IsNotExist(err) {
			t.Fatalf("unexpected tool installation: %v", err)
		}
		out, _ = invoke(t, cli, root, 3, "check", "dependent", "--format=json")
		if r := decode(t, out); len(r.Checks) != 1 || r.Checks[0].Status != "blocked" || r.Scope != "focused" {
			t.Errorf("unexpected focused outcome: %s", out)
		}
		calls(t, root, "fail\npass\n")
	})

	t.Run("non-executable tool remains incomplete", func(t *testing.T) {
		root := consumer(t, `[[checks]]
id = "tool"
command = ["./engineering.toml"]
`)
		out, _ := invoke(t, cli, root, 3, "verify", "--format=json")
		r := decode(t, out)
		if r.ExitCode != 3 || len(r.Checks) != 1 || r.Checks[0].Status != "incomplete" ||
			r.Checks[0].ExitCode != nil || !strings.Contains(r.Checks[0].Message, "cannot start") {
			t.Fatalf("unexpected native startup report: %s", out)
		}
	})

	t.Run("global setup failure", func(t *testing.T) {
		if _, err := exec.LookPath("strace"); err != nil {
			t.Skip("injecting setup failures requires strace")
		}
		for _, tc := range []struct{ fault, message string }{
			{"chdir:error=EACCES", "cannot enter consumer root"},
			{"prctl:error=EPERM", "cannot enable child process cleanup"},
		} {
			t.Run(tc.fault, func(t *testing.T) {
				root := consumer(t, mixed)
				// Fail setup in the installed CLI after manifest validation.
				trace := []string{"-f", "-o", os.DevNull, "-e", "trace=chdir,prctl", "-e", "inject=" + tc.fault, "--", cli}
				run := func(args ...string) (string, string) {
					t.Helper()
					return invoke(t, "strace", root, 4, append(trace, args...)...)
				}
				for _, selection := range []struct {
					scope     string
					args, ids []string
				}{
					{"full", []string{"verify"}, []string{"assertion", "unit"}},
					{"focused", []string{"check", "unit"}, []string{"unit"}},
				} {
					out, _ := run(append(selection.args, "--format=json")...)
					r := decode(t, out)
					total := len(selection.ids)
					if r.ExitCode != 4 || r.Scope != selection.scope || r.Message != tc.message ||
						r.Summary.Total != total || r.Summary.Blocked != total || len(r.Checks) != total {
						t.Fatalf("lost blocked selection: %s", out)
					}
					human, diag := run(selection.args...)
					if strings.TrimSpace(diag) != tc.message || !strings.Contains(human, "(exit 4)") ||
						!strings.Contains(human, fmt.Sprintf("0/%d passed", total)) ||
						!strings.Contains(human, fmt.Sprintf("%d blocked", total)) {
						t.Fatalf("unexpected %s report: %s\n%s", selection.scope, human, diag)
					}
					for i, id := range selection.ids {
						c := r.Checks[i]
						if c.ID != id || c.Status != "blocked" || c.ExitCode != nil || c.Signal != 0 ||
							!strings.Contains(human, fmt.Sprintf("%q  blocked", id)) {
							t.Fatalf("unexpected outcome for %s: %+v\n%s", id, c, human)
						}
					}
				}
				// A failed diagnostic must not suppress a writable report.
				args := append([]string{"-c", `exec strace "$@" 2>/dev/full`, "sh"}, trace...)
				human, _ := invoke(t, "/bin/sh", root, 4, append(args, "check", "unit")...)
				if !strings.Contains(human, `"unit"  blocked`) || !strings.Contains(human, "0/1 passed") {
					t.Fatalf("lost report with unwritable stderr: %s", human)
				}
				noCalls(t, root)
			})
		}
	})

	t.Run("descriptor exhaustion during setup", func(t *testing.T) {
		// Limit only the installed CLI. Linux stdio and Go's poller use
		// five descriptors. Both output pipes fit at nine, but starting
		// the child still needs stdin and the process launch pipe.
		const limited = `ulimit -n "$1" && shift && exec "$@"`
		for _, tc := range []struct{ limit, want string }{
			{"6", "cannot create stdout pipe"},
			{"7", "cannot create stderr pipe"},
			{"9", "cannot prepare child process"},
			{"10", "cannot prepare child process"},
			{"11", "cannot prepare child process"},
		} {
			t.Run("limit "+tc.limit, func(t *testing.T) {
				root := consumer(t, mixed)
				out, _ := invoke(t, "/bin/sh", root, 4, "-c", limited, "sh", tc.limit, cli, "verify", "--format=json")
				r := decode(t, out)
				if r.ExitCode != 4 || r.Message != "" || r.Summary.Total != 2 || r.Summary.Incomplete != 2 || len(r.Checks) != 2 {
					t.Fatalf("lost setup failure or independent check: %s", out)
				}
				for _, c := range r.Checks {
					if c.Status != "incomplete" || c.ExitCode != nil || c.Signal != 0 || c.OutputIncomplete ||
						!strings.Contains(c.Message, tc.want) || !strings.Contains(c.Message, syscall.EMFILE.Error()) {
						t.Fatalf("unexpected setup failure: %+v", c)
					}
				}
				human, _ := invoke(t, "/bin/sh", root, 4, "-c", limited, "sh", tc.limit, cli, "check", "unit")
				if !strings.Contains(human, r.Checks[1].Message) || !strings.Contains(human, "(exit 4)") {
					t.Fatalf("missing setup diagnostic: %s", human)
				}
				noCalls(t, root)
			})
		}
	})

	t.Run("plan shows bound and prerequisite", func(t *testing.T) {
		root := consumer(t, mixed+"after = 'assertion'\ntimeoutMs = 321\n")
		out, _ := invoke(t, cli, root, 0, "plan", "--format=json")
		if r := decode(t, out); len(r.Plan) != 2 || r.Plan[0].TimeoutMS != 60000 ||
			r.Plan[1].After != "assertion" || r.Plan[1].TimeoutMS != 321 {
			t.Fatalf("unexpected effective plan: %s", out)
		}
		human, _ := invoke(t, cli, root, 0, "plan")
		if !strings.Contains(human, "321 ms") || !strings.Contains(human, `after "assertion"`) {
			t.Fatalf("missing settings: %s", human)
		}
	})

	t.Run("validate whole plan before execution", func(t *testing.T) {
		for _, bad := range []string{"after='unit'", "after='missing'", "after=''", "after=1", "timeoutMs=0", "timeoutMs=-1", "timeoutMs=60001", "timeoutMs='1'",
			"after='assertion'\n[[checks]]\nid='third'\ncommand=['./native', 'pass']\nafter='assertion'"} {
			root := consumer(t, mixed+bad+"\n")
			out, _ := invoke(t, cli, root, 2, "check", "assertion", "--format=json")
			if r := decode(t, out); r.ExitCode != 2 || !strings.Contains(r.Message, strings.Split(bad, "=")[0]) {
				t.Errorf("unexpected diagnostic for %s: %s", bad, out)
			}
			noCalls(t, root)
		}
	})

	const tree = `[[checks]]
id = "server"
command = ["./native", "tree"]
`
	t.Run("V04 mixed failures and cleanup", func(t *testing.T) {
		root := consumer(t, mixed+tree+`timeoutMs = 750
[[checks]]
id = "client"
after = "server"
command = ["./native", "pass", "unexpected"]
[[checks]]
id = "independent"
command = ["./native", "pass", "last"]
`)
		out, _ := invoke(t, cli, root, 3, "verify", "--format=json")
		assertStopped(t, root)
		r := decode(t, out)
		s := r.Summary
		if r.ExitCode != 3 || len(r.Checks) != 5 || s.Total != 5 || s.Failed != 1 || s.Passed != 2 || s.TimedOut != 1 || s.Blocked != 1 ||
			r.Checks[0].ExitCode == nil || *r.Checks[0].ExitCode != 23 ||
			r.Checks[2].Status != "timedOut" || r.Checks[2].Signal != int(syscall.SIGKILL) || r.Checks[2].ExitCode != nil ||
			r.Checks[3].Status != "blocked" || r.Checks[4].Status != "passed" {
			t.Fatalf("unexpected mixed report: %s", out)
		}
		calls(t, root, "fail\npass\ntree\nlisten\npass|last\n")
		human, _ := invoke(t, cli, root, 3, "verify")
		assertStopped(t, root)
		for _, want := range []string{`"assertion"  failed`, "exit 23", `"server"  timedOut`, "signal 9", `"client"  blocked`, `"independent"  passed`, "2/5 passed", "1 failed", "1 timed out", "1 blocked", "(exit 3)"} {
			if !strings.Contains(human, want) {
				t.Errorf("missing %q in %s", want, human)
			}
		}
	})

	t.Run("helper holds both pipes after native success", func(t *testing.T) {
		root := consumer(t, strings.Replace(tree, "tree", "linger", 1)+"timeoutMs = 3000\n")
		out, _ := invoke(t, cli, root, 3, "verify", "--format=json")
		assertStopped(t, root)
		r := decode(t, out)
		if len(r.Checks) != 1 || r.Checks[0].Status != "incomplete" || r.Checks[0].ExitCode == nil || *r.Checks[0].ExitCode != 0 ||
			!strings.Contains(r.Checks[0].Message, "output") {
			t.Fatalf("unexpected report for inherited pipes: %s", out)
		}
	})

	t.Run("failed native exit retains incomplete drainage", func(t *testing.T) {
		root := consumer(t, strings.Replace(tree, `"tree"`, `"linger", "fail"`, 1)+"timeoutMs = 3000\n")
		out, _ := invoke(t, cli, root, 3, "verify", "--format=json")
		assertStopped(t, root)
		r := decode(t, out)
		if r.ExitCode != 3 || r.Summary.Failed != 1 || len(r.Checks) != 1 || r.Checks[0].Status != "failed" ||
			r.Checks[0].ExitCode == nil || *r.Checks[0].ExitCode != 23 || !r.Checks[0].OutputIncomplete {
			t.Fatalf("lost failure or drain gap: %s", out)
		}
		human, _ := invoke(t, cli, root, 3, "verify")
		assertStopped(t, root)
		for _, want := range []string{"exit 23", "failed", "draining child output", "(exit 3)"} {
			if !strings.Contains(human, want) {
				t.Errorf("missing %q in %s", want, human)
			}
		}
	})

	t.Run("timeout during drain takes precedence over native failure", func(t *testing.T) {
		root := consumer(t, `[[checks]]
id = "server"
command = ["./native", "linger", "fail"]
timeoutMs = 120
`)
		out, _ := invoke(t, cli, root, 3, "verify", "--format=json")
		assertStopped(t, root)
		r := decode(t, out)
		if r.ExitCode != 3 || r.Summary.TimedOut != 1 || r.Summary.Failed != 0 ||
			len(r.Checks) != 1 || r.Checks[0].Status != "timedOut" || !r.Checks[0].OutputIncomplete ||
			r.Checks[0].ExitCode == nil || *r.Checks[0].ExitCode != 23 {
			t.Fatalf("lost timeout, drain gap or native exit: %s", out)
		}
	})

	t.Run("V05 interrupt tree", func(t *testing.T) {
		root := consumer(t, strings.Replace(tree, "tree", "detached", 1)+mixed)
		r := interruptCheck(t, cli, root, os.Interrupt, nil)
		if r.ExitCode != 130 || len(r.Checks) != 3 || r.Summary.Interrupted != 1 || r.Summary.Blocked != 2 ||
			r.Checks[0].Status != "interrupted" || r.Checks[0].Signal == 0 || r.Checks[1].Status != "blocked" {
			t.Fatalf("unexpected interruption: %+v", r)
		}
		calls(t, root, "detached\nlisten|detached\n")
	})

	t.Run("deadline stops a leader that changes groups", func(t *testing.T) {
		root := consumer(t, strings.Replace(tree, "tree", "regroup", 1)+"timeoutMs = 200\n"+mixed)
		out, _ := invoke(t, cli, root, 3, "verify", "--format=json")
		r := decode(t, out)
		if len(r.Checks) != 3 || r.Checks[0].Status != "timedOut" || r.Checks[0].Signal != int(syscall.SIGKILL) || r.Checks[2].Status != "passed" {
			t.Fatalf("missed leader or independent check: %s", out)
		}
		calls(t, root, "regroup\nfail\npass\n")
	})

	t.Run("cancellation during drain stops the active group", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			mode string
			sig  os.Signal
		}{
			{"deadline", "late", nil},
			{"intermediate changes groups", "nested", nil},
			{"interrupt", "late", os.Interrupt},
			{"terminate", "late", syscall.SIGTERM},
			{"orphan on deadline", "orphan", nil},
			{"orphan on interrupt", "orphan", os.Interrupt},
			{"orphan on terminate", "orphan", syscall.SIGTERM},
			{"detached parent on interrupt", "detached-orphan", os.Interrupt},
			{"writer on deadline", "writer", nil},
			{"writer on interrupt", "writer", os.Interrupt},
			{"writer on terminate", "writer", syscall.SIGTERM},
		} {
			t.Run(tc.name, func(t *testing.T) {
				late := strings.Replace(tree, "tree", tc.mode, 1)
				var r response
				var root string
				want := "interrupted"
				if tc.sig == nil {
					root = consumer(t, late+"timeoutMs = 120\n")
					out, _ := invoke(t, cli, root, 3, "verify", "--format=json")
					assertStopped(t, root)
					r = decode(t, out)
					want = "timedOut"
				} else {
					root = consumer(t, late)
					r = interruptCheck(t, cli, root, tc.sig, exited)
				}
				if len(r.Checks) != 1 || r.Checks[0].Status != want || r.Checks[0].ExitCode == nil || *r.Checks[0].ExitCode != 0 {
					t.Fatalf("lost cancellation or leader exit: %+v", r)
				}
			})
		}
	})

	t.Run("interrupt during timeout cleanup preserves the timeout", func(t *testing.T) {
		root := consumer(t, strings.Replace(tree, "tree", "detached", 1)+"timeoutMs = 400\n"+mixed)
		// Hold a writer outside the child tree so the interrupt can arrive
		// during drainage even when all descendants stop immediately.
		var writer *os.File
		r := interruptCheck(t, cli, root, os.Interrupt, func(pid int) bool {
			if writer == nil {
				var err error
				writer, err = os.OpenFile(fmt.Sprintf("/proc/%d/fd/1", pid), os.O_WRONLY, 0)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { writer.Close() })
			}
			return exited(pid)
		})
		if r.ExitCode != 130 || len(r.Checks) != 3 || r.Summary.TimedOut != 1 || r.Summary.Blocked != 2 ||
			r.Checks[0].Status != "timedOut" || r.Checks[0].Signal != int(syscall.SIGKILL) {
			t.Fatalf("interrupt replaced timeout: %+v", r)
		}
		calls(t, root, "detached\nlisten|detached\n")
	})

	t.Run("cannot write report", func(t *testing.T) {
		root := consumer(t, mixed)
		full, err := os.OpenFile("/dev/full", os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer full.Close()
		cmd := exec.Command(cli, "verify", "--format=json")
		var diag bytes.Buffer
		cmd.Dir, cmd.Stdout, cmd.Stderr = root, full, &diag
		if err := cmd.Run(); cmd.ProcessState.ExitCode() != 4 || !strings.Contains(diag.String(), "cannot write result") {
			t.Fatalf("want write failure exit 4, got %v, %s", err, &diag)
		}
		calls(t, root, "fail\npass\n")
	})
}

func interruptCheck(t *testing.T, cli, root string, sig os.Signal, ready func(int) bool) response {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, cli, "verify", "--format=json")
	cmd.Dir, cmd.WaitDelay = root, time.Second
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	// Wait for the listener and the requested interruption point.
	for {
		if _, err := os.Stat(filepath.Join(filepath.Dir(root), "ready")); err == nil {
			leader, _, _, _ := listenerInfo(t, root)
			if ready == nil || ready(leader) {
				break
			}
		}
		if ctx.Err() != nil {
			t.Fatalf("did not reach interruption point: %v", cmd.Wait())
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := cmd.Process.Signal(sig); err != nil {
		t.Error(err)
	}
	if err := cmd.Wait(); cmd.ProcessState.ExitCode() != 130 {
		t.Fatalf("want interrupt exit 130, got %v, %s", err, &out)
	}
	assertStopped(t, root)
	return decode(t, out.String())
}

// A leader can have exited without being reaped yet. assertStopped still
// requires every process to be gone when the CLI returns.
func exited(pid int) bool {
	stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	return os.IsNotExist(err) || bytes.Contains(stat, []byte(") Z "))
}

func listenerInfo(t *testing.T, root string) (leader, parent, child int, address string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(filepath.Dir(root), "ready"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fmt.Sscan(string(data), &leader, &parent, &child, &address); err != nil {
		t.Fatal(err)
	}
	return leader, parent, child, address
}

func assertStopped(t *testing.T, root string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(filepath.Dir(root), "late")); !os.IsNotExist(err) {
		t.Errorf("helper ran after cancellation: %v", err)
	}
	leader, parent, child, address := listenerInfo(t, root)
	assertReleased(t, address, leader, parent, child)
}

func assertReleased(t *testing.T, address string, pids ...int) {
	t.Helper()
	for _, pid := range pids {
		if err := syscall.Kill(pid, 0); err != syscall.ESRCH {
			t.Errorf("process %d still present: %v", pid, err)
		}
	}
	ln, err := net.Listen("tcp4", address)
	if err != nil {
		t.Fatalf("listener still bound: %v", err)
	}
	ln.Close()
}
