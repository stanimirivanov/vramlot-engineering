package verify

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"

	"golang.org/x/sys/unix"
)

// ProviderPin belongs to the consumer. A local match does not establish
// independent approval of the selection.
type ProviderPin struct {
	Version string `toml:"version" json:"version"`
	Target  string `toml:"target" json:"target"`
	Path    string `toml:"path" json:"path"`
	SHA256  string `toml:"sha256" json:"sha256"`
}

type ProviderState struct {
	Pin     *ProviderPin `json:"pin,omitempty"`
	Path    string       `json:"path,omitempty"`
	SHA256  string       `json:"sha256,omitempty"`
	Status  string       `json:"status"`
	Message string       `json:"message,omitempty"`
}

var versionLabel = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.+-]*$`)
var checksum = regexp.MustCompile(`^[0-9a-f]{64}$`)

const (
	providerReady   = "ready"
	providerMissing = "missing"
)

func needsProvider(checks []Check) bool {
	return slices.ContainsFunc(checks, func(c Check) bool { return c.RequiresProvider })
}

func (p *Plan) HasProvider() bool {
	return p.Provider != nil || needsProvider(p.Checks)
}

func (s *ProviderState) Ready() bool {
	return s != nil && s.Status == providerReady && s.Pin != nil && s.Path != "" && s.SHA256 != "" && s.SHA256 == s.Pin.SHA256
}

func (s *ProviderState) gap(status, message string) *ProviderState {
	s.Status, s.Message = status, message
	return s
}

// Resolve relative to the selected checkout, never the caller or PATH.
// Only the explicit bootstrap operation can create the isolated directory.
func (p *Plan) ProviderStatus(ctx context.Context) *ProviderState {
	pin := p.Provider
	s := &ProviderState{Pin: pin}
	if pin == nil || !versionLabel.MatchString(pin.Version) || !checksum.MatchString(pin.SHA256) || pin.Path == "" || pin.Target == "" {
		return s.gap("unpinned", "provider requires a version, target, path and SHA-256")
	}
	if pin.Target != "linux/amd64" || runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		return s.gap("unsupported", "provider target must match Linux AMD64")
	}
	dir := filepath.Join(p.Root, ".vramlot")
	name := filepath.Base(pin.Path)
	path := filepath.Join(dir, name)
	if !versionLabel.MatchString(name) || (pin.Path != path && pin.Path != ".vramlot/"+name) {
		return s.gap("invalidPath", "provider must be a direct child of the checkout's .vramlot directory")
	}
	s.Path = path
	parent, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return s.gap(providerMissing, "provider is missing, use bootstrap --from FILE")
	}
	if err != nil || !parent.IsDir() {
		return s.gap("unavailable", "provider directory must be a regular directory")
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return s.gap(providerMissing, "provider is missing, use bootstrap --from FILE")
	}
	if err != nil || !info.Mode().IsRegular() {
		return s.gap("unavailable", "provider must be a regular file")
	}
	s.SHA256, err = fileDigest(ctx, path, make([]byte, 32<<10))
	if err != nil {
		return s.gap("unavailable", "cannot read provider")
	}
	if s.SHA256 != pin.SHA256 {
		return s.gap("mismatch", "provider SHA-256 mismatch")
	}
	if _, err := exec.LookPath(path); err != nil {
		return s.gap("notExecutable", "provider is not executable")
	}
	s.Status = providerReady
	return s
}

func (p *Plan) Bootstrap(ctx context.Context, from string) *ProviderState {
	s := p.ProviderStatus(ctx)
	if s.Status != providerMissing || from == "" {
		return s
	}
	if !filepath.IsAbs(from) {
		from = p.Root + "/" + from
	}
	info, err := os.Lstat(from)
	if err != nil || !info.Mode().IsRegular() {
		return s.gap("invalidSource", "provider source must be a regular executable")
	}
	if _, err := exec.LookPath(from); err != nil {
		return s.gap("invalidSource", "provider source is not executable")
	}
	if err := s.activate(ctx, from); err != nil {
		// A concurrent bootstrap may already have activated this selection.
		if current := p.ProviderStatus(ctx); current.Status != providerMissing {
			return current
		}
		return s.gap("unavailable", err.Error())
	}
	return p.ProviderStatus(ctx)
}

// Create a private staging file in the destination directory. Only link
// the checked copy into place, never replacing an existing entry.
func (s *ProviderState) activate(ctx context.Context, from string) error {
	dir := filepath.Dir(s.Path)
	unavailable := errors.New("cannot prepare provider without replacing an existing file")
	if err := os.Mkdir(dir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return unavailable
	}
	fd, err := unix.Open(dir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return unavailable
	}
	defer unix.Close(fd)
	name := ".prepare-" + rand.Text()
	tmp, err := unix.Openat(fd, name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC, 0600)
	if err != nil {
		return unavailable
	}
	defer unix.Unlinkat(fd, name, 0)
	f := os.NewFile(uintptr(tmp), name)
	sum, err := copyAndDigest(ctx, from, make([]byte, 32<<10), f)
	if err == nil && sum == s.Pin.SHA256 {
		err = f.Chmod(0700)
	}
	if closeErr := f.Close(); err != nil || closeErr != nil {
		return errors.New("cannot copy provider source")
	}
	if sum != s.Pin.SHA256 {
		return errors.New("provider source SHA-256 mismatch")
	}
	if ctx.Err() != nil || unix.Linkat(fd, name, fd, filepath.Base(s.Path), 0) != nil {
		return unavailable
	}
	return nil
}
