package main_test

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// A caller's Git environment must never redirect fixture writes.
func isolateGit(t *testing.T) {
	t.Helper()
	for _, variable := range os.Environ() {
		key, _, _ := strings.Cut(variable, "=")
		if strings.HasPrefix(key, "GIT_") {
			t.Setenv(key, "") // Restore the original value at cleanup.
			if err := os.Unsetenv(key); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
}

func git(t *testing.T, root string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func commitConsumer(t *testing.T, root string) {
	t.Helper()
	git(t, root, "init", "-q")
	git(t, root, "add", "engineering.toml")
	git(t, root, "-c", "user.name=Test", "-c", "user.email=test@example.invalid",
		"-c", "commit.gpgsign=false", "commit", "--allow-empty", "-qm", "test consumer")
}

func TestInputs(t *testing.T) {
	isolateGit(t)
	cli := installCLI(t)
	const sample = "schema=1\n[[checks]]\nid='unit'\ncommand=['/bin/true', 'private-argument']\n"
	checkout := func(t *testing.T, content string) string {
		t.Helper()
		root := consumerRoot(t)
		manifest(t, root, content)
		commitConsumer(t, root)
		return root
	}
	verify := func(t *testing.T, root string, code int) response {
		t.Helper()
		out, _ := invoke(t, cli, root, code, "verify", "--format=json")
		r := decode(t, out)
		if r.ExitCode != code || strings.Contains(out, "private-argument") {
			t.Fatalf("unexpected report: %s", out)
		}
		return r
	}

	t.Run("checkout revision manifest and effective plan", func(t *testing.T) {
		root := checkout(t, sample)
		first := verify(t, root, 0)
		in := first.Inputs
		if in.Revision != git(t, root, "rev-parse", "HEAD") || in.ManifestSHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(sample))) ||
			len(in.PlanSHA256) != 64 || len(in.SourceSHA256) != 64 || in.Files != 1 || len(in.Issues) != 0 {
			t.Fatalf("missing input identity: %+v", in)
		}
		other := verify(t, checkout(t, sample), 0)
		if first.Root == other.Root || in.SourceSHA256 != other.Inputs.SourceSHA256 || in.PlanSHA256 != other.Inputs.PlanSHA256 {
			t.Fatalf("root and content identities conflated: %+v", other)
		}
		commitConsumer(t, root)
		if same := verify(t, root, 0).Inputs; same.Revision == in.Revision || same.SourceSHA256 != in.SourceSHA256 {
			t.Fatalf("lost revision-only change: %+v", same)
		}
		manifest(t, root, sample+"timeoutMs=60000\n")
		if same := verify(t, root, 0).Inputs; same.ManifestSHA256 == in.ManifestSHA256 || same.PlanSHA256 != in.PlanSHA256 || same.SourceSHA256 == in.SourceSHA256 {
			t.Fatalf("explicit default must change only file identities: %+v", same)
		}
		manifest(t, root, strings.Replace(sample, "private-argument", "new", 1))
		if verify(t, root, 0).Inputs.PlanSHA256 == in.PlanSHA256 {
			t.Fatal("effective plan omitted argument values")
		}
	})

	t.Run("incomplete inputs preserve native evidence", func(t *testing.T) {
		for _, tc := range []struct {
			name, want string
			change     func(*testing.T, string)
		}{
			{"no Git", "Git", func(t *testing.T, root string) { t.Setenv("PATH", t.TempDir()) }},
			{"redirected repository", "GIT_DIR", func(t *testing.T, root string) {
				t.Setenv("GIT_DIR", filepath.Join(checkout(t, sample), ".git"))
			}},
			{"redirected work tree", "Git root", func(t *testing.T, root string) {
				git(t, root, "config", "core.worktree", t.TempDir())
			}},
			{"unreadable file", "unreadable", func(t *testing.T, root string) {
				if os.Geteuid() == 0 {
					t.Skip("root can read files with no permission bits")
				}
				if err := os.WriteFile(filepath.Join(root, "unreadable"), []byte("private-argument"), 0000); err != nil {
					t.Fatal(err)
				}
			}},
			{"redirected common directory", "Git root", func(t *testing.T, root string) {
				other := checkout(t, sample)
				if err := os.WriteFile(filepath.Join(root, ".git", "commondir"), []byte(filepath.Join(other, ".git")+"\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}},
			{"unsupported symlink", "link", func(t *testing.T, root string) {
				if err := os.Symlink("/dev/null", filepath.Join(root, "link")); err != nil {
					t.Fatal(err)
				}
			}},
			{"special file", "pipe", func(t *testing.T, root string) {
				if err := syscall.Mkfifo(filepath.Join(root, "pipe"), 0600); err != nil {
					t.Fatal(err)
				}
			}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				root := checkout(t, sample)
				tc.change(t, root)
				r := verify(t, root, 3)
				if r.Summary.Passed != 1 || r.Checks[0].ExitCode == nil || *r.Checks[0].ExitCode != 0 || !strings.Contains(strings.Join(r.Inputs.Issues, " "), tc.want) {
					t.Fatalf("lost evidence or input diagnostic: %+v", r)
				}
			})
		}
	})
	t.Run("redirected Git storage", func(t *testing.T) {
		other := checkout(t, sample)
		commitConsumer(t, other) // Same files, different revision.
		reject := func(t *testing.T, root string) {
			t.Helper()
			git(t, root, "rev-parse", "--verify", "HEAD^{commit}") // Still resolves.
			r := verify(t, root, 3)
			if r.Inputs.Revision != "" || !strings.Contains(strings.Join(r.Inputs.Issues, " "), "Git") ||
				r.Summary.Passed != 1 || r.Checks[0].ExitCode == nil || *r.Checks[0].ExitCode != 0 {
				t.Fatalf("borrowed Git identity or lost native evidence: %+v", r)
			}
		}
		t.Run("shared clone", func(t *testing.T) {
			root := t.TempDir()
			git(t, root, "clone", "-q", "--shared", other, ".")
			reject(t, root)
		})
		for _, names := range [][]string{{"refs", "objects"}, {"objects"}, {"refs/heads"}} {
			t.Run(strings.Join(names, " and "), func(t *testing.T) {
				root := checkout(t, sample)
				for _, name := range names {
					path := filepath.Join(root, ".git", name)
					target := filepath.Join(t.TempDir(), "storage")
					if err := os.Rename(path, target); err != nil {
						t.Fatal(err)
					}
					if len(names) == 2 {
						target = filepath.Join(other, ".git", name)
					}
					if err := os.Symlink(target, path); err != nil {
						t.Fatal(err)
					}
				}
				reject(t, root)
			})
		}
	})
	t.Run("no borrowing an enclosing repository", func(t *testing.T) {
		dir := filepath.Join(checkout(t, sample), "nested")
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		manifest(t, dir, sample)
		out, _ := invoke(t, cli, dir, 3, "verify", "--root", dir, "--format=json")
		r := decode(t, out)
		if r.Inputs.Revision != "" || len(r.Inputs.Issues) == 0 {
			t.Fatalf("borrowed identity: %+v", r.Inputs)
		}
	})
	t.Run("lasting change outranks native finding", func(t *testing.T) {
		root := checkout(t, "schema=1\n[[checks]]\nid='edit'\ncommand=['/bin/sh','-c','echo edit >> input; exit 23']\n")
		out, _ := invoke(t, cli, root, 3, "check", "edit", "--format=json")
		r := decode(t, out)
		if r.ExitCode != 3 || r.Summary.Failed != 1 || r.Checks[0].ExitCode == nil || *r.Checks[0].ExitCode != 23 ||
			!strings.Contains(strings.Join(r.Inputs.Issues, " "), "changed") {
			t.Fatalf("missing drift or failure: %s", out)
		}
		human, _ := invoke(t, cli, root, 3, "verify")
		if !strings.Contains(human, "changed") || !strings.Contains(human, "exit 23") || !strings.Contains(human, "(exit 3)") {
			t.Fatalf("lost evidence: %s", human)
		}
	})

	t.Run("relative executable from a logical working directory", func(t *testing.T) {
		physical, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		root := filepath.Join(physical, "consumer")
		if err := os.Mkdir(root, 0700); err != nil {
			t.Fatal(err)
		}
		manifest(t, root, "schema=1\n[[checks]]\nid='unit'\ncommand=['../tool']\n")
		commitConsumer(t, root)
		alias := filepath.Join(t.TempDir(), "alias")
		if err := os.Symlink(root, alias); err != nil {
			t.Fatal(err)
		}
		// The kernel follows ".." from the physical checkout, even though
		// the caller's PWD names the symlink.
		realTool := filepath.Join(physical, "tool")
		script := []byte("#!/bin/sh\necho '# changed' >> \"$0\"\n")
		if err := os.WriteFile(realTool, script, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(filepath.Dir(alias), "tool"), []byte("#!/bin/sh\nexit 23\n"), 0700); err != nil {
			t.Fatal(err)
		}
		r := verify(t, alias, 3)
		want := toolIdentity{Path: realTool, SHA256: fmt.Sprintf("%x", sha256.Sum256(script))}
		if r.Root != root || r.Summary.Passed != 1 || r.Checks[0].Tool == nil || *r.Checks[0].Tool != want ||
			!strings.Contains(strings.Join(r.Inputs.Issues, " "), "executable changed") {
			t.Fatalf("missed physical executable or its change: %+v", r)
		}
	})
	t.Run("PATH and absolute Go agree with native observations", func(t *testing.T) {
		path, err := exec.LookPath("go")
		if err != nil {
			t.Fatal(err)
		}
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil {
			t.Fatal(err)
		}
		bytes, err := os.ReadFile(resolved)
		if err != nil {
			t.Fatal(err)
		}
		version, err := exec.Command(path, "version").Output()
		if err != nil {
			t.Fatal(err)
		}
		want := toolIdentity{Path: resolved, Version: strings.TrimSpace(string(version)), SHA256: fmt.Sprintf("%x", sha256.Sum256(bytes))}
		root := checkout(t, fmt.Sprintf("schema=1\n[[checks]]\nid='path'\ncommand=['go','env','GOOS']\n[[checks]]\nid='absolute'\ncommand=[%q,'env','GOARCH']\n", path))
		r := verify(t, root, 0)
		if r.Inputs.Git.Version != git(t, root, "--version") || !filepath.IsAbs(r.Inputs.Git.Path) {
			t.Fatalf("missing Git identity: %+v", r.Inputs.Git)
		}
		for _, c := range r.Checks {
			if c.Tool == nil || *c.Tool != want {
				t.Fatalf("%s tool = %+v, want %+v", c.ID, c.Tool, want)
			}
		}
		human, _ := invoke(t, cli, root, 0, "check", "absolute")
		for _, s := range []string{want.Path, want.Version, want.SHA256, r.Inputs.Revision, r.Inputs.Git.Version} {
			if !strings.Contains(human, s) {
				t.Fatalf("missing %s in %s", s, human)
			}
		}
	})
	t.Run("failed version probe cannot certify a passing check", func(t *testing.T) {
		node := filepath.Join(t.TempDir(), "node")
		root := checkout(t, fmt.Sprintf("schema=1\n[[checks]]\nid='unit'\ncommand=[%q,'unit']\n", node))
		const script = `#!/bin/sh
if [ "$1" = --version ]; then echo private-argument; exit 1; fi
if [ "$EDIT_TOOL" = yes ]; then echo '# changed' >> "$0"; fi
`
		if err := os.WriteFile(node, []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("EDIT_TOOL", "no")
		r := verify(t, root, 3)
		if r.Summary.Passed != 1 || !strings.Contains(strings.Join(r.Inputs.Issues, " "), "version") {
			t.Fatalf("lost version gap: %+v", r)
		}
		t.Setenv("EDIT_TOOL", "yes")
		r = verify(t, root, 3)
		issues := strings.Join(r.Inputs.Issues, " ")
		if r.Summary.Passed != 1 || !strings.Contains(issues, "version") || !strings.Contains(issues, "executable changed") {
			t.Fatalf("failed version probe masked executable drift: %s", issues)
		}
	})

	t.Run("ignored initializer changes compiled behavior", func(t *testing.T) {
		t.Setenv("GOPROXY", "off")
		t.Setenv("GOWORK", "off")
		t.Setenv("GOTOOLCHAIN", "local")
		root := checkout(t, "schema=1\n[[checks]]\nid='run'\ncommand=['go','run','.']\n")
		write := func(name, content string) {
			t.Helper()
			if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
		}
		write("go.mod", "module example.invalid/input\n\ngo 1.24\n")
		write("main.go", "package main\nvar ready bool\nfunc main(){if !ready{panic(\"not initialized\")}}\n")
		write(".gitignore", "extra.go\n")
		git(t, root, "add", ".gitignore", "main.go", "go.mod")
		commitConsumer(t, root)
		before := verify(t, root, 1)
		write("extra.go", "package main\nfunc init(){ready=true}\n")
		if git(t, root, "status", "--porcelain") != "" {
			t.Fatal("extra.go should be ignored")
		}
		after := verify(t, root, 0)
		warm := verify(t, root, 0)
		if before.Summary.Failed != 1 || after.Summary.Passed != 1 || before.Inputs.Revision != after.Inputs.Revision ||
			before.Inputs.SourceSHA256 == after.Inputs.SourceSHA256 || warm.Inputs.SourceSHA256 != after.Inputs.SourceSHA256 {
			t.Fatalf("ignored file did not distinguish results: %+v, %+v, %+v", before, after, warm)
		}
	})
	for _, tc := range []struct{ name, edit string }{
		{"external tool replacement", `echo changed > "$0"`},
		{"external tool loses execute permission", `chmod -x "$0"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "tool")
			if err := os.WriteFile(path, []byte("#!/bin/sh\n"+tc.edit+"\n"), 0700); err != nil {
				t.Fatal(err)
			}
			root := checkout(t, fmt.Sprintf("schema=1\n[[checks]]\nid='unit'\ncommand=[%q]\n", path))
			r := verify(t, root, 3)
			if r.Summary.Passed != 1 || !strings.Contains(strings.Join(r.Inputs.Issues, " "), "executable changed") {
				t.Fatalf("missing executable change: %+v", r)
			}
		})
	}

	t.Run("last version probe changes executable bytes", func(t *testing.T) {
		bin := t.TempDir()
		node, earlier := filepath.Join(bin, "node"), filepath.Join(bin, "earlier")
		const script = `#!/bin/sh
if [ "$1" = --version ]; then
    if [ -f "$0.ran" ]; then
        echo '# changed' >> "$0"
        echo '# changed' >> "$(dirname "$0")/earlier"
    fi
    echo v20.0.0
else
    touch "$0.ran"
fi
`
		if err := os.WriteFile(node, []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(earlier, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
			t.Fatal(err)
		}
		root := checkout(t, fmt.Sprintf(`schema=1
[[checks]]
id="first"
command=[%q]
[[checks]]
id="last"
command=[%q,"unit"]
`, earlier, node))
		r := verify(t, root, 3)
		issues := strings.Join(r.Inputs.Issues, " ")
		if r.Summary.Passed != 2 || !strings.Contains(issues, `"first": executable changed`) ||
			!strings.Contains(issues, `"last": executable changed`) || r.Checks[1].Tool == nil ||
			r.Checks[1].Tool.SHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(script))) {
			t.Fatalf("missed lasting drift or lost initial evidence: %+v", r)
		}
	})
	t.Run("final Git probe", func(t *testing.T) {
		bin := t.TempDir()
		nativeGit, err := exec.LookPath("git")
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv("NATIVE_GIT", nativeGit)
		const script = `#!/bin/sh
if [ "$1" = rev-parse ] && [ -f "$CHECK_TOOL.ran" ]; then
    if [ "$REDIRECT" = objects ]; then
        mv .git/objects "$CHECK_TOOL.objects" && ln -s "$CHECK_TOOL.objects" .git/objects || exit 1
    else
        echo '# changed' >> "$0"
        echo '# changed' >> "$CHECK_TOOL"
    fi
fi
exec "$NATIVE_GIT" "$@"
`
		if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
		run := func(t *testing.T, redirect string) string {
			t.Helper()
			tool := filepath.Join(t.TempDir(), "tool")
			if err := os.WriteFile(tool, []byte("#!/bin/sh\ntouch \"$0.ran\"\n"), 0700); err != nil {
				t.Fatal(err)
			}
			root := checkout(t, fmt.Sprintf("schema=1\n[[checks]]\nid='unit'\ncommand=[%q]\n", tool))
			t.Setenv("CHECK_TOOL", tool)
			t.Setenv("REDIRECT", redirect)
			t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
			r := verify(t, root, 3)
			if r.Summary.Passed != 1 {
				t.Fatalf("lost native evidence: %+v", r)
			}
			return strings.Join(r.Inputs.Issues, " ")
		}
		t.Run("changes Git and a check tool", func(t *testing.T) {
			issues := run(t, "")
			if !strings.Contains(issues, "Git executable changed") || !strings.Contains(issues, `"unit": executable changed`) {
				t.Fatalf("missed executable drift during last Git probe: %s", issues)
			}
		})
		t.Run("redirects object storage", func(t *testing.T) {
			if issues := run(t, "objects"); !strings.Contains(issues, "redirected Git storage") {
				t.Fatalf("missed redirected storage during last Git probe: %s", issues)
			}
		})
	})
	t.Run("metadata pipe failure is a harness error", func(t *testing.T) {
		if _, err := exec.LookPath("strace"); err != nil {
			t.Skip("injecting setup failures requires strace")
		}
		root := checkout(t, sample+"[[checks]]\nid='dependent'\nafter='unit'\ncommand=['/bin/true']\n")
		// The focused dependent is blocked, so only metadata probes need pipes.
		out, _ := invoke(t, "strace", root, 4, "-f", "-o", os.DevNull, "-e", "trace=pipe2", "-e", "inject=pipe2:error=EMFILE:when=1", "--", cli, "check", "dependent", "--format=json")
		r := decode(t, out)
		if r.ExitCode != 4 || !r.Inputs.HarnessFailure || r.Summary.Blocked != 1 || !strings.Contains(strings.Join(r.Inputs.Issues, " "), "pipe") {
			t.Fatalf("lost metadata setup failure: %s", out)
		}
	})

	t.Run("a prior check replaces the next executable", func(t *testing.T) {
		bin := t.TempDir()
		path := filepath.Join(bin, "probe")
		if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
		root := checkout(t, fmt.Sprintf(`schema=1
[[checks]]
id="replace"
command=["/bin/cp","/bin/true",%q]
[[checks]]
id="later"
command=["probe"]
`, path))
		r := verify(t, root, 3)
		if r.Summary.Passed != 2 || !strings.Contains(strings.Join(r.Inputs.Issues, " "), "executable changed") {
			t.Fatalf("missed early replacement: %+v", r)
		}
	})
	t.Run("blocked tool is never probed", func(t *testing.T) {
		root := checkout(t, sample+"[[checks]]\nid='dependent'\nafter='unit'\ncommand=['./node']\n")
		if err := os.WriteFile(filepath.Join(root, "node"), []byte("#!/bin/sh\necho called > marker\n"), 0700); err != nil {
			t.Fatal(err)
		}
		out, _ := invoke(t, cli, root, 3, "check", "dependent", "--format=json")
		r := decode(t, out)
		if _, err := os.Stat(filepath.Join(root, "marker")); !os.IsNotExist(err) || r.Summary.Blocked != 1 || r.Checks[0].Tool != nil || len(r.Inputs.Issues) != 0 {
			t.Fatalf("probed a blocked tool: %s", out)
		}
	})

	t.Run("unchanged files cannot hide a new HEAD", func(t *testing.T) {
		root := checkout(t, `schema=1
[[checks]]
id="advance"
command=["git","-c","user.name=Test","-c","user.email=test@example.invalid","-c","commit.gpgsign=false","commit","--allow-empty","-qm","advance"]
`)
		before := git(t, root, "rev-parse", "HEAD")
		r := verify(t, root, 3)
		if r.Summary.Passed != 1 || r.Inputs.Revision != before || before == git(t, root, "rev-parse", "HEAD") ||
			!strings.Contains(strings.Join(r.Inputs.Issues, " "), "revision changed") {
			t.Fatalf("lost revision drift: %+v", r)
		}
	})
}
