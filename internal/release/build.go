// Package release builds and checks the Linux AMD64 engineering distribution.
package release

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/mod/semver"
)

func validTag(tag string) bool {
	return semver.IsValid(tag) && semver.Canonical(tag) == tag
}

func git(args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"--no-replace-objects"}, args...)...)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	return strings.TrimSuffix(string(out), "\n"), err
}

func cleanRevision(tag string) (string, error) {
	if !validTag(tag) {
		return "", fmt.Errorf("expected a vMAJOR.MINOR.PATCH tag")
	}
	if prefix, err := git("rev-parse", "--show-prefix"); err != nil || prefix != "" {
		return "", fmt.Errorf("run at the checkout root")
	}
	object, err := git("show-ref", "--verify", "--hash", "refs/tags/"+tag)
	if err != nil {
		return "", fmt.Errorf("require exact tag %s: %w", tag, err)
	}
	rev, err := git("rev-parse", "--verify", object+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("resolve tag %s: %w", tag, err)
	}
	if head, err := git("rev-parse", "HEAD"); err != nil || head != rev {
		return "", fmt.Errorf("HEAD must match %s", tag)
	}
	if status, err := git("status", "--porcelain", "--ignored", "--untracked-files=all"); err != nil || status != "" {
		return "", fmt.Errorf("need a clean checkout including ignored files")
	}
	files, err := git("ls-files", "-v", "-z")
	if err != nil {
		return "", err
	}
	for file := range strings.SplitSeq(files, "\x00") {
		if file != "" && !strings.HasPrefix(file, "H ") {
			return "", fmt.Errorf("need a full checkout without hidden changes")
		}
	}
	return rev, nil
}

func goCommand(dir string, args ...string) *exec.Cmd {
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOENV=off", "GOWORK=off", "GOTOOLCHAIN=local", "GOFLAGS=", "GOEXPERIMENT=", "GOPROXY=off", "CGO_ENABLED=0", "GOOS=linux", "GOARCH=amd64", "GOAMD64=v1")
	cmd.Stderr = os.Stderr
	return cmd
}

// Compile the named commit, even if the working files change during the build.
func compile(info *record, stage string) ([]byte, error) {
	source := filepath.Join(stage, "source.tar")
	if _, err := git("archive", "--format=tar", "--output", source, info.Revision); err != nil {
		return nil, err
	}
	dir := filepath.Join(stage, "source")
	if err := os.Mkdir(dir, 0700); err != nil {
		return nil, err
	}
	if err := exec.Command("tar", "-xf", source, "-C", dir).Run(); err != nil {
		return nil, fmt.Errorf("extract source: %w", err)
	}
	toolchain, err := goCommand(dir, "env", "GOVERSION").Output()
	if err != nil {
		return nil, err
	}
	info.GoVersion = strings.TrimSpace(string(toolchain))
	path := filepath.Join(stage, program)
	if err := goCommand(dir, "build", "-trimpath", "-buildvcs=false", "-mod=readonly", "-ldflags", "-X=main.version="+info.Version, "-o", path, "./cmd/vramlot-eng").Run(); err != nil {
		return nil, fmt.Errorf("build %s: %w", info.Version, err)
	}
	if err := checkVersion(path, info.Version); err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}

func Build(tag, destination string) error {
	rev, err := cleanRevision(tag)
	if err != nil {
		return err
	}
	info := record{Tag: tag, Revision: rev, Version: tag + "+" + rev, Target: target}
	return publish(destination, func(stage, out string) error {
		binary, err := compile(&info, stage)
		if err != nil {
			return err
		}
		var buf bytes.Buffer
		tw := tar.NewWriter(&buf)
		if err := tw.WriteHeader(&tar.Header{Name: program, Typeflag: tar.TypeReg, Mode: 0755, Size: int64(len(binary))}); err != nil {
			return err
		}
		if _, err := tw.Write(binary); err != nil {
			return err
		}
		if err := tw.Close(); err != nil {
			return err
		}
		info.ArchiveSHA256 = digest(buf.Bytes())
		info.ExecutableSHA256 = digest(binary)
		data, err := json.MarshalIndent(info, "", "  ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(out, program+".tar"), buf.Bytes(), 0600); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(out, "release.json"), append(data, '\n'), 0600); err != nil {
			return err
		}
		if current, err := cleanRevision(tag); err != nil || current != rev {
			return fmt.Errorf("checkout or tag changed, use a clean checkout with output outside it")
		}
		return nil
	})
}
