package release

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/stanimirivanov/vramlot-engineering/internal/recordjson"
	"golang.org/x/sys/unix"
)

const program = "vramlot-eng"
const target = "linux/amd64"
const maxBytes = 64 << 20

type record struct {
	Tag              string `json:"tag"`
	Revision         string `json:"revision"`
	Version          string `json:"version"`
	Target           string `json:"target"`
	GoVersion        string `json:"goVersion"`
	ArchiveSHA256    string `json:"archiveSHA256"`
	ExecutableSHA256 string `json:"executableSHA256"`
}

func digest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

func checkVersion(path, version string) error {
	out, err := exec.Command(path, "--version").Output()
	if err != nil || strings.TrimSpace(string(out)) != program+" "+version {
		return fmt.Errorf("expected %s version %s", program, version)
	}
	return nil
}

// Only the result directory becomes visible at the destination. A competing
// writer or an existing installation always wins, even for an empty directory.
func publish(destination string, prepare func(stage, out string) error) error {
	dest, err := filepath.Abs(destination)
	if err != nil {
		return err
	}
	stage, err := os.MkdirTemp(filepath.Dir(dest), ".package-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	out := filepath.Join(stage, "result")
	if err := os.Mkdir(out, 0700); err != nil {
		return err
	}
	if err := prepare(stage, out); err != nil {
		return err
	}
	return unix.Renameat2(unix.AT_FDCWD, out, unix.AT_FDCWD, dest, unix.RENAME_NOREPLACE)
}

func readBounded(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if len(data) > maxBytes {
		return nil, fmt.Errorf("package exceeds size limit")
	}
	return data, err
}

// Unpack requires an independently trusted record. The archive is verified
// before parsing and the executable before writing or running it.
func Unpack(trusted, archive, destination string) error {
	var info record
	if !recordjson.Read(trusted, &info, false) {
		return fmt.Errorf("invalid release record")
	}
	if !validTag(info.Tag) || !regexp.MustCompile("^[0-9a-f]{40}([0-9a-f]{24})?$").MatchString(info.Revision) || info.Version != info.Tag+"+"+info.Revision || info.Target != target || info.GoVersion == "" {
		return fmt.Errorf("invalid release identity")
	}
	raw, err := readBounded(archive)
	if err != nil {
		return err
	}
	if digest(raw) != info.ArchiveSHA256 {
		return fmt.Errorf("archive SHA-256 mismatch")
	}
	tr := tar.NewReader(bytes.NewReader(raw))
	h, err := tr.Next()
	if err != nil || h.Name != program || h.Typeflag != tar.TypeReg || h.Size <= 0 || h.Size > maxBytes {
		return fmt.Errorf("expected regular %s archive member", program)
	}
	binary, err := io.ReadAll(tr)
	if err != nil {
		return err
	}
	if _, err := tr.Next(); err != io.EOF {
		return fmt.Errorf("expected a single archive member")
	}
	if digest(binary) != info.ExecutableSHA256 {
		return fmt.Errorf("executable SHA-256 mismatch")
	}
	return publish(destination, func(_, out string) error {
		path := filepath.Join(out, program)
		if err := os.WriteFile(path, binary, 0755); err != nil {
			return err
		}
		staged, err := readBounded(path)
		if err != nil || digest(staged) != info.ExecutableSHA256 {
			return fmt.Errorf("staged executable SHA-256 mismatch")
		}
		return checkVersion(path, info.Version)
	})
}
