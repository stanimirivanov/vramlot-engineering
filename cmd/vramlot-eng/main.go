package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/stanimirivanov/vramlot-engineering/internal/verify"
)

const version = "dev"
const resultSchema = 1

const usage = `Usage:
  vramlot-eng --help
  vramlot-eng --version
  vramlot-eng plan [--root DIR] [--format human|json]

Inspect the checks in engineering.toml without running them.`

type result struct {
	SchemaVersion      int         `json:"schemaVersion"`
	EngineeringVersion string      `json:"engineeringVersion"`
	Command            string      `json:"command,omitempty"`
	ExitCode           int         `json:"exitCode"`
	Message            string      `json:"message,omitempty"`
	Root               string      `json:"root,omitempty"`
	ManifestSchema     int         `json:"manifestSchema,omitempty"`
	Plan               []checkInfo `json:"plan,omitempty"`
}

// Keep consumer arguments out of both output formats.
type checkInfo struct {
	ID            string `json:"id"`
	Executable    string `json:"executable"`
	ArgumentCount int    `json:"argumentCount"`
}

func main() {
	// Report a closed stdout pipe as a result write failure.
	signal.Ignore(syscall.SIGPIPE)
	os.Exit(run(os.Args[1:]))
}

// Select the error format even if a malformed argument precedes --format.
func wantsJSON(args []string) bool {
	for i, arg := range args {
		if arg == "--format=json" || (arg == "--format" && i+1 < len(args) && args[i+1] == "json") {
			return true
		}
	}
	return false
}

type options struct {
	command string
	root    string
}

func parse(args []string) (options, error) {
	var o options
	var formatSeen bool
	for len(args) > 0 {
		arg := args[0]
		args = args[1:]
		switch arg {
		case "--help", "--version", "plan":
			if o.command != "" {
				return o, errors.New("specify only one command")
			}
			o.command = arg
			continue
		}
		name, value, inline := strings.Cut(arg, "=")
		if name != "--root" && name != "--format" {
			return o, errors.New("unknown command or option, see --help")
		}
		if !inline && len(args) > 0 && !strings.HasPrefix(args[0], "--") {
			value, args = args[0], args[1:]
		}
		switch name {
		case "--root":
			if o.root != "" || value == "" {
				return o, errors.New("specify --root once with a nonempty directory")
			}
			o.root = value
		case "--format":
			if formatSeen || (value != "json" && value != "human") {
				return o, errors.New("specify --format once with human or json")
			}
			formatSeen = true
		}
	}
	if o.command == "" {
		return o, errors.New("expected a command, see --help")
	}
	if o.command != "plan" && o.root != "" {
		return o, errors.New("--root requires plan")
	}
	return o, nil
}

func assess(args []string) result {
	o, err := parse(args)
	r := result{SchemaVersion: resultSchema, EngineeringVersion: version, Command: o.command}
	if err != nil {
		r.ExitCode, r.Message = 2, err.Error()
		return r
	}
	switch r.Command {
	case "--help":
		r.Message = usage
	case "--version":
		r.Message = "vramlot-eng " + version
	case "plan":
		plan, err := verify.LoadPlan(o.root)
		if err != nil {
			r.ExitCode, r.Message = 2, err.Error()
			break
		}
		r.Root, r.ManifestSchema = plan.Root, plan.Schema
		for _, c := range plan.Checks {
			r.Plan = append(r.Plan, checkInfo{c.ID, c.Command[0], len(c.Command) - 1})
		}
	}
	return r
}

func run(args []string) int {
	r := assess(args)
	if err := render(r, wantsJSON(args), os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "cannot write result")
		return 4
	}
	return r.ExitCode
}

func render(r result, asJSON bool, out, errOut io.Writer) error {
	if asJSON {
		return json.NewEncoder(out).Encode(r)
	}
	if r.ExitCode != 0 {
		out = errOut
	}
	if r.Message != "" {
		_, err := fmt.Fprintln(out, r.Message)
		return err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Plan for %s (manifest schema %d)\n", r.Root, r.ManifestSchema)
	for _, c := range r.Plan {
		fmt.Fprintf(&b, "  %s  %s (arguments: %d)\n", c.ID, c.Executable, c.ArgumentCount)
	}
	_, err := io.WriteString(out, b.String())
	return err
}
