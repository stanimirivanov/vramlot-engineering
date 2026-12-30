package main_test

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
)

const testProvider = "#!/bin/sh\nexit 0\n"

func providerDigest(content string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(content)))
}

const providerProbe = `
[[checks]]
id = "probe"
requiresProvider = true
command = ["node", "-e", "require('node:child_process').execFileSync(process.env.VRAMLOT_PROVIDER)"]
`

func pinProvider(t *testing.T, root, bytes string) string {
	t.Helper()
	manifestText := readFixture(t, root, "engineering.toml")
	var original struct{ Provider struct{ SHA256 string } }
	if _, err := toml.Decode(manifestText, &original); err != nil || original.Provider.SHA256 == "" {
		t.Fatalf("missing fixture pin: %v", err)
	}
	return strings.Replace(manifestText, original.Provider.SHA256, providerDigest(bytes), 1)
}

func TestProviderPreparation(t *testing.T) {
	isolateGit(t)
	cli := installCLI(t)
	const wrong = "#!/bin/sh\nexit 42\n"
	const leaf = "provider-v1"
	sum := providerDigest(testProvider)
	source := filepath.Join(t.TempDir(), leaf)
	write := func(t *testing.T, path, bytes string, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(path, []byte(bytes), mode); err != nil {
			t.Fatal(err)
		}
	}
	write(t, source, testProvider, 0700)
	conflict := filepath.Join(t.TempDir(), leaf)
	write(t, conflict, wrong, 0700)
	t.Setenv("PATH", filepath.Dir(conflict)+":"+os.Getenv("PATH"))
	t.Setenv("VRAMLOT_PROVIDER", conflict)
	for _, selection := range []string{"relative", "absolute"} {
		t.Run(selection, func(t *testing.T) {
			root := independentUI(t)
			dest := filepath.Join(root, ".vramlot", leaf)
			decl := pinProvider(t, root, testProvider) + providerProbe
			if selection == "absolute" {
				decl = strings.Replace(decl, ".vramlot/"+leaf, dest, 1)
			}
			manifest(t, root, decl)
			commitConsumer(t, root)
			run := func(code int, args ...string) response {
				t.Helper()
				out, _ := invoke(t, cli, filepath.Dir(root), code, append(args, "--root", root, "--format=json")...)
				r := decode(t, out)
				if r.ExitCode != code || readFixture(t, root, "engineering.toml") != decl || readFixture(t, filepath.Dir(source), leaf) != testProvider {
					t.Fatal(out)
				}
				return r
			}
			missing := func() {
				t.Helper()
				if _, err := os.Lstat(dest); !os.IsNotExist(err) {
					t.Fatalf("destination changed: %v", err)
				}
			}
			blocked := func() {
				t.Helper()
				r := run(3, "verify")
				if r.Summary.Passed != 2 || r.Summary.Blocked != 1 || r.Checks[2].ExitCode != nil || !strings.Contains(r.Checks[2].Message, "provider") {
					t.Fatalf("%+v", r)
				}
				run(0, "check", "unit")
			}
			run(0, "plan")
			if r := run(3, "doctor"); r.Provider == nil || r.Provider.Status != "missing" || r.Provider.Path != dest {
				t.Fatalf("unexpected diagnosis: %+v", r.Provider)
			}
			missing()
			blocked()
			missing()
			run(3, "bootstrap", "--from", conflict)
			missing()
			if r := run(0, "bootstrap", "--from", source); r.Provider == nil || r.Provider.Status != "ready" || r.Provider.SHA256 != sum || r.Provider.Pin.SHA256 != sum || r.Provider.Path != dest {
				t.Fatalf("unexpected activation: %+v", r.Provider)
			}
			assertUnchanged := func(name string, expected int) {
				t.Helper()
				before, err := os.Stat(dest)
				if err != nil {
					t.Fatal(err)
				}
				original := readFixture(t, root, ".vramlot/"+leaf)
				for _, args := range [][]string{{"doctor"}, {"bootstrap", "--from", source}, {"bootstrap"}, {"check", "probe"}, {"verify"}} {
					r := run(expected, args...)
					after, err := os.Stat(dest)
					if err != nil || !os.SameFile(before, after) || after.Mode() != before.Mode() || after.ModTime() != before.ModTime() || readFixture(t, root, ".vramlot/"+leaf) != original {
						t.Fatalf("%s changed by %v", name, args)
					}
					state := r.Provider
					if args[0] == "verify" || args[0] == "check" {
						state = r.Inputs.Provider
					}
					if state == nil || state.Status != name {
						t.Fatalf("%v: want %s, got %+v", args, name, state)
					}
					if args[0] == "verify" && (expected == 0 && r.Summary.Passed != 3 || expected == 3 && r.Summary.Passed != 2) {
						t.Fatalf("%s: %+v", name, r)
					}
				}
			}
			if readFixture(t, root, ".vramlot/"+leaf) != testProvider {
				t.Fatal("wrong bytes activated")
			}
			assertUnchanged("ready", 0)
			if err := os.Chmod(dest, 0600); err != nil {
				t.Fatal(err)
			}
			assertUnchanged("notExecutable", 3)
			write(t, dest, wrong, 0700)
			if err := os.Chmod(dest, 0700); err != nil {
				t.Fatal(err)
			}
			assertUnchanged("mismatch", 3)
			blocked()
			decl = strings.Replace(decl, sum, "", 1)
			manifest(t, root, decl)
			assertUnchanged("unpinned", 3)
		})
	}
}

func TestProviderBoundaries(t *testing.T) {
	isolateGit(t)
	cli := installCLI(t)
	root := independentUI(t)
	dir := filepath.Join(root, ".vramlot")
	source := filepath.Join(root, "input")
	if err := os.WriteFile(source, []byte(testProvider), 0700); err != nil {
		t.Fatal(err)
	}
	decl := pinProvider(t, root, testProvider) + providerProbe
	for _, bad := range []string{
		strings.Replace(decl, "[provider]", "[provider]\nunknown=true", 1),
		strings.Replace(decl, "[provider]", "[[provider]]", 1),
		strings.Replace(decl, "requiresProvider = true", "requiresProvider = 'true'", 1),
	} {
		manifest(t, root, bad)
		invoke(t, cli, root, 2, "plan")
	}
	manifest(t, root, decl)
	invoke(t, cli, root, 2, "doctor", "--from", "input")
	invoke(t, cli, root, 2, "bootstrap", "--from", "input", "--from", "input")
	invoke(t, cli, root, 3, "bootstrap")
	other := t.TempDir()
	if err := os.Symlink(other, dir); err != nil {
		t.Fatal(err)
	}
	invoke(t, cli, root, 3, "bootstrap", "--from", "input")
	if files, err := os.ReadDir(other); err != nil || len(files) != 0 {
		t.Fatalf("followed directory link: %v %v", files, err)
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{strings.Replace(decl, ".vramlot/provider-v1", "../outside", 1), strings.Replace(decl, "linux/amd64", "linux/arm64", 1)} {
		manifest(t, root, bad)
		invoke(t, cli, root, 3, "bootstrap", "--from", "input")
	}
	manifest(t, root, decl)
	// Both processes must see a complete selection even if they race to create it.
	var procs []*exec.Cmd
	for range 2 {
		cmd := exec.CommandContext(t.Context(), cli, "bootstrap", "--from", "input", "--root", root)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		procs = append(procs, cmd)
	}
	for _, cmd := range procs {
		if err := cmd.Wait(); err != nil {
			t.Error(err)
		}
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 || files[0].Name() != "provider-v1" {
		t.Fatalf("activation leftovers: %v %v", files, err)
	}
	out, _ := invoke(t, cli, root, 0, "doctor")
	if !strings.Contains(out, "ready") || !strings.Contains(out, providerDigest(testProvider)) {
		t.Fatal(out)
	}
	// A completed negative assertion retains its native exit and the matching pin.
	manifest(t, root, strings.Replace(decl, `require('node:child_process').execFileSync(process.env.VRAMLOT_PROVIDER)`, `require('node:assert/strict').equal(require('node:child_process').execFileSync(process.env.VRAMLOT_PROVIDER,{encoding:'utf8'}),'expected')`, 1))
	out, _ = invoke(t, cli, root, 1, "verify", "--format=json")
	r := decode(t, out)
	if r.Inputs.Provider.Status != "ready" || r.Summary.Failed != 1 || r.Summary.Blocked != 0 || r.Checks[2].ExitCode == nil || *r.Checks[2].ExitCode != 1 {
		t.Fatal(out)
	}

	// Replace the input after the initial observation but before the dependent check.
	// No version probe of the blocked command may run.
	marker := filepath.Join(t.TempDir(), "probed")
	t.Setenv("PROBE_MARKER", marker)
	if err := os.WriteFile(filepath.Join(root, "node"), []byte("#!/bin/sh\necho probed > \"$PROBE_MARKER\"\necho v26.0.0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	replaced := strings.Replace(decl, `"node", "--check", "client.mjs"`, `"node", "-e", "require('node:fs').writeFileSync('.vramlot/provider-v1','replaced')"`, 1)
	manifest(t, root, strings.Replace(replaced, providerProbe, strings.Replace(providerProbe, `"node"`, `"./node"`, 1), 1))
	out, _ = invoke(t, cli, root, 3, "verify", "--format=json")
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("blocked provider probe ran")
	}
	r = decode(t, out)
	if r.Summary.Blocked != 1 || r.Checks[2].ExitCode != nil || !strings.Contains(r.Checks[2].Message, "mismatch") {
		t.Fatal(out)
	}

	// If identification itself changes the file, the probe has already
	// run. Report incomplete identification without launching the check.
	if err := os.WriteFile(filepath.Join(dir, "provider-v1"), []byte(testProvider), 0700); err != nil {
		t.Fatal(err)
	}
	const changeDuringProbe = `#!/bin/sh
if [ "$1" = --version ]; then
  echo replaced > .vramlot/provider-v1
  echo v26.0.0
else
  echo launched > "$PROBE_MARKER"
fi
`
	if err := os.WriteFile(filepath.Join(root, "node"), []byte(changeDuringProbe), 0700); err != nil {
		t.Fatal(err)
	}
	out, _ = invoke(t, cli, root, 3, "check", "probe", "--format=json")
	r = decode(t, out)
	if r.Summary.Incomplete != 1 || r.Checks[0].ExitCode != nil || !strings.Contains(r.Checks[0].Message, "mismatch") {
		t.Fatal(out)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("check launched after provider replacement during identification")
	}
}

func TestProviderUndeclared(t *testing.T) {
	isolateGit(t)
	cli := installCLI(t)
	root := consumerRoot(t)
	const sample = "schema=1\n[[checks]]\nid='independent'\ncommand=['/bin/true']\n"
	manifest(t, root, sample)
	invoke(t, cli, root, 0, "doctor")
	manifest(t, root, sample+providerProbe)
	commitConsumer(t, root)
	invoke(t, cli, root, 3, "doctor")
	invoke(t, cli, root, 3, "bootstrap")
	out, _ := invoke(t, cli, root, 3, "verify", "--format=json")
	if r := decode(t, out); r.Summary.Passed != 1 || r.Summary.Blocked != 1 || r.Inputs.Provider.Status != "unpinned" {
		t.Fatal(out)
	}
}
