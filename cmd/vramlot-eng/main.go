package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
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
  vramlot-eng check [--] ID [--root DIR] [--format human|json]
  vramlot-eng verify [--root DIR] [--format human|json]

Inspect the plan or run the checks declared in engineering.toml.`

type result struct {
	SchemaVersion      int              `json:"schemaVersion"`
	EngineeringVersion string           `json:"engineeringVersion"`
	Command            string           `json:"command,omitempty"`
	ExitCode           int              `json:"exitCode"`
	Message            string           `json:"message,omitempty"`
	Root               string           `json:"root,omitempty"`
	ManifestSchema     int              `json:"manifestSchema,omitempty"`
	Plan               []checkInfo      `json:"plan,omitempty"`
	Scope              string           `json:"scope,omitempty"`
	Inputs             *verify.Inputs   `json:"inputs,omitempty"`
	Checks             []verify.Outcome `json:"checks,omitempty"`
	Summary            *verify.Summary  `json:"summary,omitempty"`
}

// Keep consumer arguments out of both output formats.
type checkInfo struct {
	TestSource    string   `json:"testSource,omitempty"`
	RequiredTests []string `json:"requiredTests,omitempty"`
	ID            string   `json:"id"`
	Executable    string   `json:"executable"`
	ArgumentCount int      `json:"argumentCount"`
	TimeoutMS     int      `json:"timeoutMs"`
	After         string   `json:"after,omitempty"`
}

func main() {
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
	id      string
	root    string
	json    bool
}

func parse(args []string) (o options, err error) {
	// On error, inspect only unconsumed arguments. A literal check ID
	// such as "--format=json" has already been consumed as data.
	defer func() {
		if err != nil {
			o.json = o.json || wantsJSON(args)
		}
	}()
	var formatSeen bool
	for len(args) > 0 {
		arg := args[0]
		args = args[1:]
		switch arg {
		case "--help", "--version", "plan", "verify", "check":
			if o.command != "" {
				return o, errors.New("specify only one command")
			}
			o.command = arg
			if arg == "check" {
				literal := len(args) > 0 && args[0] == "--"
				if literal {
					args = args[1:]
				}
				if len(args) == 0 || args[0] == "" || (!literal && strings.HasPrefix(args[0], "--")) {
					return o, errors.New("check requires one check ID")
				}
				o.id, args = args[0], args[1:]
			}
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
			o.json = o.json || value == "json"
			if formatSeen || (value != "json" && value != "human") {
				return o, errors.New("specify --format once with human or json")
			}
			formatSeen = true
		}
	}
	if o.command == "" {
		return o, errors.New("expected a command, see --help")
	}
	if (o.command == "--help" || o.command == "--version") && o.root != "" {
		return o, errors.New("--root requires a consumer command")
	}
	return o, nil
}

func execute(o options, parseErr error) result {
	r := result{SchemaVersion: resultSchema, EngineeringVersion: version, Command: o.command}
	if parseErr != nil {
		r.ExitCode, r.Message = 2, parseErr.Error()
		return r
	}
	switch r.Command {
	case "--help":
		r.Message = usage
	case "--version":
		r.Message = "vramlot-eng " + version
	case "plan", "verify", "check":
		plan, err := verify.LoadPlan(o.root)
		if err != nil {
			r.ExitCode, r.Message = 2, err.Error()
			break
		}
		r.Root, r.ManifestSchema = plan.Root, plan.Schema
		for _, c := range plan.Checks {
			r.Plan = append(r.Plan, checkInfo{
				ID: c.ID, Executable: c.Command[0], ArgumentCount: len(c.Command) - 1,
				TimeoutMS: c.TimeoutMS, After: c.After,
				TestSource: c.TestSource, RequiredTests: c.RequiredTests,
			})
		}
		if o.command == "plan" {
			return r
		}
		selected := plan.Checks
		r.Scope = "full"
		if o.command == "check" {
			r.Scope = "focused"
			i := slices.IndexFunc(selected, func(c verify.Check) bool { return c.ID == o.id })
			if i < 0 {
				r.ExitCode, r.Message = 2, "unknown check ID, use plan to list declared checks"
				return r
			}
			selected = selected[i : i+1]
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		r.Checks, r.Inputs, err = plan.Run(ctx, selected)
		summary, code := verify.Assess(selected, r.Checks, r.Inputs)
		// If setup blocked the whole selection, report the cause once.
		// A check-specific setup error is on its incomplete outcome.
		if err != nil && summary.Blocked == summary.Total {
			r.Message = err.Error()
		}
		r.Summary = &summary
		r.ExitCode = verify.ExecutionExit(code, ctx.Err() != nil, err)
	}
	return r
}

func run(args []string) int {
	o, err := parse(args)
	r := execute(o, err)
	// Only the report writer should ignore SIGPIPE. Native commands inherit
	// ignored signals across exec.
	signal.Ignore(syscall.SIGPIPE)
	if err := render(r, o.json, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "cannot write result")
		return verify.ExecutionExit(r.ExitCode, false, err)
	}
	return r.ExitCode
}

func printTool(b *strings.Builder, name string, tool *verify.Tool) {
	if tool != nil {
		fmt.Fprintf(b, "    %s %q", name, tool.Path)
		if tool.Version != "" {
			fmt.Fprintf(b, " (%s)", tool.Version)
		}
		fmt.Fprintf(b, "\n    SHA-256 %s\n", cmp.Or(tool.SHA256, "unavailable"))
	}
}

func render(r result, asJSON bool, out, errOut io.Writer) error {
	for _, c := range r.Checks {
		if c.StdoutBytes != 0 || c.StderrBytes != 0 {
			fmt.Fprintf(errOut, "%q: child output redacted (stdout %d bytes, stderr %d bytes)\n", c.ID, c.StdoutBytes, c.StderrBytes)
		}
	}
	if asJSON {
		return json.NewEncoder(out).Encode(r)
	}
	var messageErr error
	if r.Message != "" {
		dest := out
		if r.ExitCode != 0 {
			dest = errOut
		}
		_, messageErr = fmt.Fprintln(dest, r.Message)
		if r.Summary == nil {
			return messageErr
		}
	}
	var b strings.Builder
	if r.Summary != nil {
		fmt.Fprintf(&b, "%s (%s) in %q\n", r.Command, r.Scope, r.Root)
		if in := r.Inputs; in != nil {
			fmt.Fprintf(&b, "  revision  %s\n", cmp.Or(in.Revision, "unavailable"))
			fmt.Fprintf(&b, "  source    %s (files %d)\n", cmp.Or(in.SourceSHA256, "unavailable"), in.Files)
			fmt.Fprintf(&b, "  manifest  %s\n  plan      %s\n", in.ManifestSHA256, in.PlanSHA256)
			printTool(&b, "Git", in.Git)
			for _, issue := range in.Issues {
				fmt.Fprintf(&b, "  input issue: %s\n", issue)
			}
		}
		for _, c := range r.Checks {
			fmt.Fprintf(&b, "  %q  %s (%d ms)", c.ID, c.Status, c.DurationMS)
			if c.ExitCode != nil {
				fmt.Fprintf(&b, " exit %d", *c.ExitCode)
			}
			if c.Signal != 0 {
				fmt.Fprintf(&b, " signal %d", c.Signal)
			}
			if c.Message != "" {
				fmt.Fprintf(&b, " %s", c.Message)
			}
			if c.CleanupUnconfirmed {
				b.WriteString(" (could not confirm process cleanup)")
			}
			b.WriteByte('\n')
			printTool(&b, "tool", c.Tool)
			if tests := c.Tests; tests != nil {
				fmt.Fprintf(&b, "    %q reported %d tests (%d passed, %d failed, %d skipped)\n", tests.Source, tests.Total, tests.Passed, tests.Failed, tests.Skipped)
				if tests.FailedChildTests > 0 {
					fmt.Fprintf(&b, "    %d failed tests in child packages\n", tests.FailedChildTests)
				}
				for _, test := range tests.Results {
					fmt.Fprintf(&b, "      %s  %q\n", test.Status, test.Name)
				}
			}
		}
		s := r.Summary
		fmt.Fprintf(&b, "%d/%d passed, %d failed, %d incomplete, %d blocked, %d timed out, %d interrupted (exit %d)\n",
			s.Passed, s.Total, s.Failed, s.Incomplete, s.Blocked, s.TimedOut, s.Interrupted, r.ExitCode)
		_, err := io.WriteString(out, b.String())
		return errors.Join(messageErr, err)
	}
	fmt.Fprintf(&b, "Plan for %q (manifest schema %d)\n", r.Root, r.ManifestSchema)
	for _, c := range r.Plan {
		fmt.Fprintf(&b, "  %q  %q (arguments: %d) timeout %d ms", c.ID, c.Executable, c.ArgumentCount, c.TimeoutMS)
		if c.After != "" {
			fmt.Fprintf(&b, " after %q", c.After)
		}
		b.WriteByte('\n')
		for _, name := range c.RequiredTests {
			fmt.Fprintf(&b, "    require %q in %q\n", name, c.TestSource)
		}
	}
	_, err := io.WriteString(out, b.String())
	return err
}
