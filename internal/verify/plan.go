// Package verify resolves, executes and assesses a consumer's declared checks.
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
const maxTimeoutMS = 60_000

type Plan struct {
	Root           string
	Schema         int
	Checks         []Check
	Provider       *ProviderPin
	manifestSHA256 string
}

type Check struct {
	ID               string
	Command          []string
	After            string
	TimeoutMS        int
	TestSource       string   `json:",omitempty"`
	RequiredTests    []string `json:",omitempty"`
	RequiresProvider bool     `json:",omitempty"`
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
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	// Decode fields individually so diagnostics can identify them without
	// echoing the decoder's input values.
	var fields map[string]toml.Primitive
	source := string(data)
	meta, err := toml.Decode(source, &fields)
	if err != nil {
		var syntax toml.ParseError
		if !errors.As(err, &syntax) {
			return nil, fmt.Errorf("%s: invalid TOML", path)
		}
		return nil, fmt.Errorf("%s:%d: invalid TOML", path, tomlErrorLine(source, syntax.Position))
	}
	// Match field names exactly. Deeper keys belong to malformed values,
	// so leave them to the type checks and keep them out of diagnostics.
	for _, key := range meta.Keys() {
		field := key[:1]
		if key[0] == "provider" {
			field = key
		}
		if key[0] == "checks" && len(key) > 1 {
			field = key[:2]
		}
		switch field.String() {
		case "schema", "checks", "checks.id", "checks.command", "checks.after", "checks.timeoutMs", "checks.testSource", "checks.requiredTests", "checks.requiresProvider",
			"provider", "provider.version", "provider.target", "provider.path", "provider.sha256":
		default:
			return nil, fmt.Errorf("%s: unknown field %q", path, field.String())
		}
	}
	plan := &Plan{Root: root, manifestSHA256: digest(data)}
	if !meta.IsDefined("schema") {
		return nil, fmt.Errorf("%s: missing schema, expected schema = %d", path, manifestSchema)
	}
	if err := meta.PrimitiveDecode(fields["schema"], &plan.Schema); err != nil {
		return nil, fmt.Errorf("%s: schema must be an integer", path)
	}
	if meta.IsDefined("provider") {
		plan.Provider = &ProviderPin{}
		if err := meta.PrimitiveDecode(fields["provider"], plan.Provider); err != nil {
			return nil, fmt.Errorf("%s: provider must be a table of strings", path)
		}
	}
	plan.Checks, err = decodeChecks(&meta, fields["checks"])
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if err := plan.validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return plan, nil
}

func tomlErrorLine(source string, pos toml.Position) int {
	// Decoder offsets exclude the byte order mark. The error can occur
	// several lines after the start of a multiline string.
	source = strings.TrimPrefix(source, "\uFEFF")
	start := min(max(pos.Start, 0), len(source))
	end := start + min(max(pos.Len, 0), len(source)-start)
	span := source[start:end]
	firstLine := 1 + strings.Count(source[:start], "\n")
	lastLine := firstLine + strings.Count(strings.TrimSuffix(span, "\n"), "\n")
	// An incomplete escape can put the reported line just before the token
	// at EOF or just after it when the decoder consumes a newline.
	line := min(max(pos.Line, firstLine), lastLine)

	// Some invalid escapes (e.g. surrogate code points) are rejected only
	// after the closing quotes. Recheck earlier lines with the same decoder,
	// preserving the newline so a valid line continuation stays valid.
	if !strings.HasSuffix(source[:start], `"""`) || !strings.HasPrefix(source[end:], `"""`) {
		return line
	}
	for n := firstLine; n < line; n++ {
		part, rest, _ := strings.Cut(span, "\n")
		span = rest
		if !strings.Contains(part, `\`) {
			continue
		}
		if _, err := toml.Decode(`v="""`+part+"\n"+`"""`, &struct{}{}); err != nil {
			return n
		}
	}
	return line
}

func decodeChecks(meta *toml.MetaData, raw toml.Primitive) ([]Check, error) {
	var entries []toml.Primitive
	if err := meta.PrimitiveDecode(raw, &entries); err != nil {
		return nil, errors.New("checks must be an array of tables")
	}
	checks := make([]Check, len(entries))
	for i, entry := range entries {
		var fields struct {
			ID               toml.Primitive  `toml:"id"`
			Command          toml.Primitive  `toml:"command"`
			After            *toml.Primitive `toml:"after"`
			TimeoutMS        *toml.Primitive `toml:"timeoutMs"`
			TestSource       *toml.Primitive `toml:"testSource"`
			RequiredTests    *toml.Primitive `toml:"requiredTests"`
			RequiresProvider *toml.Primitive `toml:"requiresProvider"`
		}
		if err := meta.PrimitiveDecode(entry, &fields); err != nil {
			return nil, fmt.Errorf("check %d must be a table", i+1)
		}
		if err := meta.PrimitiveDecode(fields.ID, &checks[i].ID); err != nil {
			return nil, fmt.Errorf("check %d: id must be a string", i+1)
		}
		if err := meta.PrimitiveDecode(fields.Command, &checks[i].Command); err != nil {
			return nil, fmt.Errorf("check %d: command must be an array of strings", i+1)
		}
		if fields.TestSource != nil || fields.RequiredTests != nil {
			if fields.TestSource == nil || fields.RequiredTests == nil ||
				meta.PrimitiveDecode(*fields.TestSource, &checks[i].TestSource) != nil ||
				meta.PrimitiveDecode(*fields.RequiredTests, &checks[i].RequiredTests) != nil ||
				len(checks[i].RequiredTests) == 0 {
				return nil, fmt.Errorf("check %d: declare testSource and a nonempty requiredTests string array together", i+1)
			}
		}
		if fields.RequiresProvider != nil && meta.PrimitiveDecode(*fields.RequiresProvider, &checks[i].RequiresProvider) != nil {
			return nil, fmt.Errorf("check %d: requiresProvider must be a boolean", i+1)
		}
		if fields.After != nil {
			if err := meta.PrimitiveDecode(*fields.After, &checks[i].After); err != nil || checks[i].After == "" {
				return nil, fmt.Errorf("check %d: after must name the preceding check", i+1)
			}
		}
		checks[i].TimeoutMS = maxTimeoutMS
		if fields.TimeoutMS != nil {
			if err := meta.PrimitiveDecode(*fields.TimeoutMS, &checks[i].TimeoutMS); err != nil || checks[i].TimeoutMS < 1 || checks[i].TimeoutMS > maxTimeoutMS {
				return nil, fmt.Errorf("check %d: timeoutMs must be an integer from 1 to %d", i+1, maxTimeoutMS)
			}
		}
	}
	return checks, nil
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
		if check.After != "" && (i == 0 || p.Checks[i-1].ID != check.After) {
			return fmt.Errorf("check %q: after must name the preceding check", check.ID)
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
		if len(check.RequiredTests) != 0 {
			if err := check.validateTests(); err != nil {
				return fmt.Errorf("check %q: %w", check.ID, err)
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
		marker := filepath.Join(dir, ".git")
		if info, err := os.Lstat(marker); err == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				info, err = os.Stat(marker)
			}
			if err != nil || (!info.Mode().IsRegular() && !info.IsDir()) {
				return "", fmt.Errorf("%s must resolve to a regular file or directory, or select a root with --root", marker)
			}
			break
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		if dir == filepath.Dir(dir) {
			break
		}
	}
	if found == "" {
		return "", fmt.Errorf("no %s found from %q, use --root to select a consumer directory", manifestName, start)
	}
	return found, nil
}
