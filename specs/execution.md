# Run a consumer

Use `vramlot-eng check unit` for focused feedback and `vramlot-eng verify` for the whole local plan. Both report what happened in this invocation. Even a full pass leaves [independent acceptance](verification.md#decide-whether-evidence-is-complete) open.

## Try a mixed result

[Install the development build](plan.md#try-it) and keep the same shell. Replace the sample declaration below. This example uses the standard Linux executables `true`, `false` and `sleep`.

```sh
cat > "$demo/consumer/engineering.toml" <<'TOML'
schema = 1

[[checks]]
id = "assertion"
command = ["false"]

[[checks]]
id = "server"
command = ["sleep", "10"]
timeoutMs = 100

[[checks]]
id = "client"
after = "server"
command = ["true"]

[[checks]]
id = "unit"
command = ["true"]
TOML
git -C "$demo/consumer" add engineering.toml
git -C "$demo/consumer" -c user.name=Example -c user.email=example@example.invalid -c commit.gpgsign=false commit -qm sample
"$cli" check unit --root "$demo/consumer"
(cd "$demo/consumer/src" && "$cli" verify --format json) || echo "verify exited $?"
```

The focused run passes 1/1 and exits 0. The full run reports the failed assertion with native exit 1, the timed-out server, the blocked client and the passing unit check. It exits 3 because evidence is incomplete. Change the server to `["true"]` and run again to see the client run and the assertion determine exit 1.

## Select checks

Both commands [resolve the consumer root](plan.md#select-a-root) and validate the entire manifest before starting a process. Review the declaration first. Execution uses your environment and permissions.

- `check ID` selects exactly one check. Use `check -- ID` for an ID starting with `--`. An unknown ID returns 2. A selected check with an `after` prerequisite is blocked because the prerequisite has no passing result in this invocation. Run `verify` to exercise both.
- `verify` visits every check in declaration order. Only a passing prerequisite allows its dependent to start. An unmet prerequisite blocks that check and leaves independent checks eligible.

The CLI looks up bare executable names on `PATH` from the consumer root, even when invoked in a subdirectory or with `--root`. If the first match comes from a relative entry, Go rejects it by default and the check is incomplete. Use an explicit path such as `./tool` for a local executable. The CLI passes each argument array directly to the executable. There is no shell expansion, retry or automatic installation.

Native tools can print credentials from their arguments, environment or files. The CLI drains both child streams. Only checks declaring [named tests](tests.md) retain a bounded copy of stdout in memory to extract test evidence. For a check that emits output, stderr identifies the check and reports the number of redacted bytes on each stream. Run the native command directly in a trusted environment to inspect its diagnostics.

Each check has its own [deadline](plan.md#declare-checks). A timeout stops that process group. SIGINT or SIGTERM to the CLI stops the active group and blocks the remaining checks. If cancellation arrives while output is draining after the leader exits, the CLI stops the group before closing the output readers. If the check timed out first, a later interrupt during cleanup leaves the timeout visible and changes the invocation exit to 130.

On Linux the CLI adopts orphaned descendants and uses `/proc` to locate surviving helpers. The cleanup allowance after the direct child exits is 250 ms to drain output and 750 ms to stop and reap descendants. Check for surviving processes and listeners before retrying if cleanup is unconfirmed.

## Read the result

Human and JSON reports use the same outcomes and exit status. JSON extends the [plan result](plan.md#read-the-result) with the selected scope, [input identities](inputs.md#compare-reports), outcomes and summary.

- `scope` is `focused` or `full`. The `plan` still describes the entire declaration.
- `inputs` records the revision, source and plan digests, Git identity and any gaps after setup. An input gap requires exit 3 even when every check passes. Each executed check also records its direct `tool` when identifiable. See the [supported checkout](inputs.md#supported-checkout).
- `checks` contains one outcome per selected ID in order, including blocked checks. Each has `id`, `status`, `durationMs` and any diagnostic `message`. A normal exit has a native `exitCode`. Signal termination has a numeric `signal`. A check that never started has neither. A true `cleanupUnconfirmed` flags a cleanup gap even if the native exit is known.
- `summary` gives the selected `total` and separate counts for `passed`, `failed`, `incomplete` (such as a missing executable or unexpected signal), `timedOut`, `blocked` and `interrupted`. Each check counts once.

If the CLI cannot enter the consumer root or enable child cleanup after selecting checks, it starts no tools. Every selected check counts as `blocked`. The report retains the selected IDs and totals, even for a focused run. The shared cause appears once in the top-level JSON `message` or on stderr for human output. The CLI exits 4 unless interrupted.

If the CLI cannot create an output pipe or runs out of file descriptors while preparing the child process, the tool never starts. The check counts as `incomplete` and reports the system error. Output pipe failures also name the affected stream. These harness failures set the invocation exit to 4 unless interrupted. A missing or non-executable tool alone produces an `incomplete` check and exit 3.

If the CLI cannot finish draining either stream, the check includes `outputIncomplete: true` and retains any native exit code. A timeout or interruption takes precedence over that code. For example, if the tool exits 23 and the deadline expires while a helper holds a pipe open, the check counts once as `timedOut` with `exitCode: 23`. Without a timeout or interruption, an output gap makes a native exit 0 count as `incomplete` and a nonzero exit still counts as `failed`. The output gap requires invocation exit 3 unless a higher-priority condition applies.

The top-level `exitCode` follows the [execution contract](../docs/engineering-architecture.md#execution-contract). Invalid input stops before execution with 2. During execution, interruption (130) takes precedence over harness or report failure (4), incomplete evidence (3), a completed negative finding (1) and success (0), in that order. Check the actual process exit too. A missing or unwritable report cannot establish a pass.
