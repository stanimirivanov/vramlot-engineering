// Package verify resolves a consumer's declared checks without running them.
package verify

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/BurntSushi/toml"
)

const manifestName = "engineering.toml"
const manifestSchema = 1

type Plan struct {
	Root   string  `toml:"-"`
	Schema int     `toml:"schema"`
	Checks []Check `toml:"checks"`
}

type Check struct {
	ID      string   `toml:"id"`
	Command []string `toml:"command"`
}

func LoadPlan(explicitRoot string) (*Plan, error) {
	root, err := findRoot(explicitRoot)
	if err != nil {
		return nil, err
	}
	if !utf8.ValidString(root) {
		return nil, errors.New("select a root with a valid UTF-8 path")
	}
	path := filepath.Join(root, manifestName)
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s must be a regular file", path)
	}
	plan := &Plan{Root: root}
	meta, err := toml.DecodeFile(path, plan)
	// The decoder also matches keys case-insensitively. Check the original
	// spelling before reporting any type error from that match.
	for _, k := range meta.Keys() {
		switch k.String() {
		case "schema", "checks", "checks.id", "checks.command":
		default:
			return nil, fmt.Errorf("%s: unknown field %q", path, k.String())
		}
	}
	if err != nil {
		// Parser diagnostics can quote arbitrary values from the manifest.
		var syntax toml.ParseError
		var file *os.PathError
		switch {
		case errors.As(err, &file):
			return nil, err
		case errors.As(err, &syntax):
			return nil, fmt.Errorf("%s:%d: invalid TOML at column %d", path, syntax.Position.Line, syntax.Position.Col)
		default:
			return nil, fmt.Errorf("%s: expected integer schema and [[checks]] with string id and string array command", path)
		}
	}
	if !meta.IsDefined("schema") {
		return nil, fmt.Errorf("%s: missing schema, expected schema = %d", path, manifestSchema)
	}
	if err := plan.validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return plan, nil
}

func (p *Plan) validate() error {
	if p.Schema != manifestSchema {
		return fmt.Errorf("unsupported schema %d, expected %d", p.Schema, manifestSchema)
	}
	if len(p.Checks) == 0 {
		return errors.New("declare at least one [[checks]] entry")
	}
	seen := make(map[string]bool)
	for i, check := range p.Checks {
		if check.ID == "" || strings.TrimSpace(check.ID) != check.ID || strings.ContainsFunc(check.ID, unicode.IsControl) {
			return fmt.Errorf("check %d needs a nonempty id without surrounding whitespace or control characters", i+1)
		}
		if seen[check.ID] {
			return fmt.Errorf("duplicate check id %q", check.ID)
		}
		seen[check.ID] = true
		if len(check.Command) == 0 || strings.TrimSpace(check.Command[0]) == "" || strings.ContainsFunc(check.Command[0], unicode.IsControl) {
			return fmt.Errorf("check %q needs a command starting with a nonempty executable", check.ID)
		}
		for _, arg := range check.Command {
			if strings.ContainsRune(arg, 0) {
				return fmt.Errorf("check %q has a NUL in its command", check.ID)
			}
		}
	}
	return nil
}

func findRoot(explicit string) (string, error) {
	path := explicit
	if !filepath.IsAbs(path) {
		cwd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		// Join and Abs would collapse "link/.." before resolving the link.
		path = cwd + string(os.PathSeparator) + path
	}
	start, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", fmt.Errorf("resolve root: %w", err)
	}
	if explicit != "" {
		return start, nil
	}
	var found string
	for dir := start; ; dir = filepath.Dir(dir) {
		// Count even a broken declaration so it cannot hide a second root.
		if _, err := os.Lstat(filepath.Join(dir, manifestName)); err == nil {
			if found != "" {
				return "", fmt.Errorf("ambiguous roots %q and %q, select one with --root", found, dir)
			}
			found = dir
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		// In a linked worktree .git is a file, in a normal checkout a directory.
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil || dir == filepath.Dir(dir) {
			break
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	if found == "" {
		return "", fmt.Errorf("no %s found from %q, use --root to select a consumer directory", manifestName, start)
	}
	return found, nil
}
