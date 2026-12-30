package verify

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

// Inputs describes the checkout at the start of execution. A partial
// observation still explains what was known when a check ran.
type Inputs struct {
	Provider       *ProviderState `json:"provider,omitempty"`
	Git            *Tool          `json:"git,omitempty"`
	Revision       string         `json:"revision,omitempty"`
	ManifestSHA256 string         `json:"manifestSHA256"`
	PlanSHA256     string         `json:"planSHA256"`
	SourceSHA256   string         `json:"sourceSHA256,omitempty"`
	Files          int            `json:"files"`
	HarnessFailure bool           `json:"harnessFailure,omitempty"`
	Issues         []string       `json:"issues,omitempty"`
}

func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

// Snapshot binds the run to the files seen by the reviewer before launch.
// Capture never invokes a submitted command or a version probe.
type Snapshot struct {
	Root           string `json:"root"`
	ManifestSHA256 string `json:"manifestSHA256"`
	SourceSHA256   string `json:"sourceSHA256"`
	ProviderSHA256 string `json:"providerSHA256,omitempty"`
}

func (p *Plan) Capture(ctx context.Context) (*Snapshot, error) {
	source, _, err := p.source(ctx)
	if err != nil {
		return nil, err
	}
	s := &Snapshot{Root: p.Root, SourceSHA256: source, ManifestSHA256: p.manifestSHA256}
	if needsProvider(p.Checks) {
		s.ProviderSHA256 = p.ProviderStatus(ctx).SHA256
	}
	return s, nil
}

func (p *Plan) observe(ctx context.Context) *Inputs {
	// Hash the normalized plan including literal arguments, without
	// publishing the arguments or conflating them with the root path.
	plan, _ := json.Marshal(struct {
		Schema   int
		Checks   []Check
		Provider *ProviderPin `json:",omitempty"`
	}{p.Schema, p.Checks, p.Provider})
	in := &Inputs{PlanSHA256: digest(plan), ManifestSHA256: p.manifestSHA256}
	var err error
	in.Git, err = in.identify(ctx, exec.Command("git"))
	if err != nil {
		in.Issues = append(in.Issues, "Git: "+err.Error())
	}
	in.Revision, err = in.revision(ctx, p.Root)
	if err != nil {
		in.Issues = append(in.Issues, err.Error())
	}
	in.SourceSHA256, in.Files, err = p.source(ctx)
	if err != nil {
		in.Issues = append(in.Issues, err.Error())
	}
	return in
}

func (in *Inputs) compare(after *Inputs) {
	in.HarnessFailure = in.HarnessFailure || after.HarnessFailure
	for _, issue := range after.Issues {
		if !slices.Contains(in.Issues, issue) {
			in.Issues = append(in.Issues, issue)
		}
	}
	if !in.Git.missing("git") && !after.Git.missing("git") && *in.Git != *after.Git {
		in.Issues = append(in.Issues, "Git executable changed during execution")
	}
	if in.Revision != "" && after.Revision != "" && in.Revision != after.Revision {
		in.Issues = append(in.Issues, "Git revision changed during execution")
	}
	if in.SourceSHA256 != "" && after.SourceSHA256 != "" && in.SourceSHA256 != after.SourceSHA256 {
		in.Issues = append(in.Issues, "source inputs changed during execution, rerun with stable inputs")
	}
}

func (in *Inputs) revision(ctx context.Context, root string) (string, error) {
	for _, key := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_NAMESPACE"} {
		if _, ok := os.LookupEnv(key); ok {
			return "", fmt.Errorf("unset %s to identify the checkout", key)
		}
	}
	cwd, err := os.Stat(".")
	top, statErr := os.Stat(root)
	if err != nil || statErr != nil || !os.SameFile(cwd, top) {
		return "", errors.New("consumer root changed")
	}
	dir := filepath.Join(root, ".git")
	if err := checkGitStorage(ctx, dir); err != nil {
		return "", err
	}
	out, ok := in.probe(ctx, "git", "rev-parse", "--show-toplevel", "--absolute-git-dir", "--path-format=absolute", "--git-common-dir", "--verify", "HEAD^{commit}")
	if !ok {
		return "", errors.New("cannot identify Git revision, check Git on PATH and commit HEAD")
	}
	// A probe can leave a redirect in place while returning a valid commit.
	if err := checkGitStorage(ctx, dir); err != nil {
		return "", err
	}
	rev, match := strings.CutPrefix(out, root+"\n"+dir+"\n"+dir+"\n")
	_, err = hex.DecodeString(rev)
	if !match || err != nil || (len(rev) != 40 && len(rev) != 64) {
		return "", errors.New("Git root, metadata directory or revision does not match the checkout")
	}
	return rev, nil
}

// Git can report local directories while borrowing refs or objects from a
// different checkout. Check the storage layout without hashing Git history.
func checkGitStorage(ctx context.Context, dir string) error {
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return errors.New("expected a standalone Git checkout at the consumer root")
	}
	alternates := filepath.Join(dir, "objects", "info", "alternates")
	for _, name := range []string{"HEAD", "commondir", "config", "index", "packed-refs", "refs", "reftable", "objects"} {
		root := filepath.Join(dir, name)
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if path == root && errors.Is(err, fs.ErrNotExist) {
				return nil // Optional metadata. Git still has to resolve HEAD.
			}
			if err != nil {
				return fmt.Errorf("cannot inspect Git storage: %w", err)
			}
			if d.Type()&fs.ModeSymlink != 0 {
				return fmt.Errorf("redirected Git storage at %q", path)
			}
			if path == alternates {
				return errors.New("Git object alternates are unsupported, use a standalone clone")
			}
			return ctx.Err()
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// A native tool can read ignored files. Include all working files and
// reuse one buffer for the entire walk, including large generated trees.
func (p *Plan) source(ctx context.Context) (string, int, error) {
	h := sha256.New()
	buf := make([]byte, 32<<10)
	files := 0
	var manifest string
	err := filepath.WalkDir(p.Root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if path == p.Root {
			if !d.IsDir() {
				return errors.New("consumer root changed")
			}
			return nil
		}
		rel, err := filepath.Rel(p.Root, path)
		if err != nil {
			return err
		}
		if rel == ".git" && d.IsDir() {
			return filepath.SkipDir
		}
		if d.Name() == ".git" {
			return fmt.Errorf("unsupported Git boundary %q", rel)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		sum := "dir"
		if !d.IsDir() {
			if !info.Mode().IsRegular() {
				return fmt.Errorf("unsupported source input %q", rel)
			}
			sum, err = fileDigest(ctx, path, buf)
			if err != nil {
				return fmt.Errorf("cannot read source input %q", rel)
			}
			if rel == manifestName {
				manifest = sum
			}
			files++
		}
		fmt.Fprintf(h, "%q %04o %s\n", rel, info.Mode().Perm(), sum)
		return nil
	})
	if err != nil {
		return "", 0, err
	}
	if manifest != p.manifestSHA256 {
		return "", 0, errors.New("engineering.toml changed after plan validation")
	}
	return hex.EncodeToString(h.Sum(nil)), files, nil
}

func fileDigest(ctx context.Context, path string, buf []byte) (string, error) {
	return copyAndDigest(ctx, path, buf, io.Discard)
}

// Hash exactly the bytes copied. The same size and cancellation checks
// apply to input observations and explicit preparation of a provider.
func copyAndDigest(ctx context.Context, path string, buf []byte, dst io.Writer) (string, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return "", errors.New("expected regular file")
	}
	h := sha256.New()
	var size int64
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n, err := f.Read(buf)
		size += int64(n)
		if size > info.Size() {
			return "", errors.New("file grew during hashing")
		}
		if _, writeErr := dst.Write(buf[:n]); writeErr != nil {
			return "", writeErr
		}
		h.Write(buf[:n])
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
	}
	if size != info.Size() {
		return "", errors.New("file shrank during hashing")
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
