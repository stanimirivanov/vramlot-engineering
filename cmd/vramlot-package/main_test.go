package main_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func run(t *testing.T, dir string, code int, name string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != code {
		t.Fatalf("%s %q: want exit %d: %v\n%s", name, args, code, err, out)
	}
	return strings.TrimSpace(string(out))
}

func write(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
}
func read(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
func sha(t *testing.T, path string) string {
	t.Helper()
	return fmt.Sprintf("%x", sha256.Sum256(read(t, path)))
}

func assertAbsent(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("expected no result at %s, got %v", path, err)
	}
}

func TestPackage(t *testing.T) {
	for _, pair := range os.Environ() {
		key, _, _ := strings.Cut(pair, "=")
		if strings.HasPrefix(key, "GIT_") {
			t.Setenv(key, "")
			if err := os.Unsetenv(key); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOWORK", "off")
	stage := t.TempDir()
	pack := filepath.Join(stage, "pack")
	run(t, ".", 0, "go", "build", "-o", pack, ".")
	repo := t.TempDir()
	for _, path := range []string{"cmd", "internal", "go.mod", "go.sum"} {
		run(t, ".", 0, "cp", "-R", "../../"+path, repo)
	}
	git := func(args ...string) string { return run(t, repo, 0, "git", args...) }
	git("init", "-q")
	git("config", "user.name", "Test")
	git("config", "user.email", "test@example.invalid")
	git("add", ".")
	git("commit", "-qm", "fixture")
	const tag = "v0.1.0"
	dest := filepath.Join(stage, "build")
	reject := func(version string) {
		t.Helper()
		run(t, repo, 1, pack, "build", version, dest)
		assertAbsent(t, dest)
	}
	reject(tag)
	git("branch", "refs/tags/"+tag)
	reject(tag)
	git("tag", "-a", "-m", "fixture", tag)
	reject("")
	dirty := filepath.Join(repo, "unexpected")
	write(t, dirty, []byte("dirty"))
	reject(tag)
	if err := os.Remove(dirty); err != nil {
		t.Fatal(err)
	}
	run(t, repo, 0, pack, "build", tag, dest)
	archive := filepath.Join(dest, "vramlot-eng.tar")
	meta := filepath.Join(dest, "release.json")
	var info struct{ Tag, Revision, Version, Target, GoVersion, ArchiveSHA256, ExecutableSHA256 string }
	if err := json.Unmarshal(read(t, meta), &info); err != nil {
		t.Fatal(err)
	}
	if info.Target != "linux/amd64" || info.Tag != tag || info.Revision != git("rev-parse", "HEAD") || info.GoVersion == "" || info.ArchiveSHA256 != sha(t, archive) {
		t.Fatalf("incomplete record: %+v", info)
	}
	install := filepath.Join(stage, "install")
	run(t, stage, 0, pack, "unpack", meta, archive, install)
	cli := filepath.Join(install, "vramlot-eng")
	if info.Version != tag+"+"+info.Revision || sha(t, cli) != info.ExecutableSHA256 || run(t, stage, 0, cli, "--version") != "vramlot-eng "+info.Version {
		t.Fatal("C01 version or bytes mismatch")
	}
	t.Run("C01 C03 renamed and repacked archives", func(t *testing.T) {
		dir := t.TempDir()
		renamed := filepath.Join(dir, "another-name")
		write(t, renamed, read(t, archive))
		for _, name := range []string{"renamed", "repacked"} {
			to := filepath.Join(dir, name)
			record := meta
			if name == "repacked" {
				run(t, install, 0, "tar", "--mtime=@123", "-cf", renamed, "vramlot-eng")
				record = repinnedArchive(t, meta, renamed)
			}
			run(t, dir, 0, pack, "unpack", record, renamed, to)
			if sha(t, filepath.Join(to, "vramlot-eng")) != info.ExecutableSHA256 {
				t.Fatal("executable changed")
			}
		}
	})
	t.Run("archive and executable failures are distinct", func(t *testing.T) {
		dir := t.TempDir()
		replacement := filepath.Join(dir, "bad.tar")
		to := filepath.Join(dir, "absent")
		write(t, replacement, []byte("damaged"))
		block := func(record, reason string) {
			t.Helper()
			if out := run(t, dir, 1, pack, "unpack", record, replacement, to); !strings.Contains(out, reason+" SHA-256 mismatch") {
				t.Fatal(out)
			}
			assertAbsent(t, to)
		}
		block(meta, "archive")
		write(t, filepath.Join(dir, "vramlot-eng"), []byte("different executable"))
		run(t, dir, 0, "tar", "-cf", replacement, "vramlot-eng")
		block(repinnedArchive(t, meta, replacement), "executable")
		run(t, dir, 1, pack, "unpack", meta, archive, install)
		ambiguous := filepath.Join(dir, "ambiguous.json")
		write(t, ambiguous, []byte(strings.Replace(string(read(t, meta)), "{", `{"ExecutableSHA256":"conflicting",`, 1)))
		run(t, dir, 1, pack, "unpack", ambiguous, archive, to)
		assertAbsent(t, to)
	})
	t.Run("C04 compile failure on another clean tag", func(t *testing.T) {
		write(t, filepath.Join(repo, "cmd/vramlot-eng/main.go"), []byte("package main\ninvalid\n"))
		git("commit", "-qam", "compile error")
		git("tag", "v0.2.0")
		for _, version := range []string{tag, "v0.2.0"} {
			to := filepath.Join(stage, "failed")
			out := run(t, repo, 1, pack, "build", version, to)
			if version == "v0.2.0" && !strings.Contains(out, "syntax error") {
				t.Fatalf("did not reach compiler: %s", out)
			}
			assertAbsent(t, to)
		}
	})
	if sha(t, cli) != info.ExecutableSHA256 || sha(t, archive) != info.ArchiveSHA256 || run(t, stage, 0, cli, "--version") != "vramlot-eng "+info.Version {
		t.Fatal("changed the prior selection")
	}
}

func repinnedArchive(t *testing.T, meta, path string) string {
	t.Helper()
	var record map[string]string
	if err := json.Unmarshal(read(t, meta), &record); err != nil {
		t.Fatal(err)
	}
	sum := sha(t, path)
	if sum == record["archiveSHA256"] {
		t.Fatal("expected new archive bytes")
	}
	record["archiveSHA256"] = sum
	data, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	result := filepath.Join(t.TempDir(), "reviewed.json")
	write(t, result, data)
	return result
}
