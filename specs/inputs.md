# Identify verification inputs

A passing check can still leave the invocation at **exit 3**. Start with `inputs.issues` in the JSON report. For example, a check that rewrites a generated file can pass against one set of bytes and leave a different set for review. Generate the file before verification and keep it stable, or put disposable output outside the checkout.

## Reproduce the four local results

Follow [the installation example](plan.md#try-it) on Linux AMD64 and keep that shell. These commands replace the sample manifest in the temporary checkout. They use Git and the standard Linux commands `true` and `false`.

```sh
cd "$demo/consumer"
printf '%s\n' 'schema = 1' '[[checks]]' 'id = "unit"' 'command = ["/bin/true"]' > engineering.toml
git add engineering.toml
git -c user.name=Example -c user.email=example@example.invalid -c commit.gpgsign=false commit -qm baseline
"$cli" verify --format json
git rev-parse HEAD
sha256sum engineering.toml
"$cli" check unknown --format json || echo "exit $?"
PATH="$demo/bin" "$cli" verify --root "$PWD" --format json || echo "exit $?"
sed -i 's/true/false/' engineering.toml
"$cli" verify --format json || echo "exit $?"
```

| Request | What to check | Exit |
|---|---|---:|
| Full baseline | `scope` is `full`, one pass. Compare `inputs.revision` and `inputs.manifestSHA256` with the next two commands. | 0 |
| Unknown ID | The request has a diagnostic and no check outcomes. | 2 |
| Restricted PATH | Missing Git prevents identification. The absolute command still passes. Its native exit is 0. | 3 |
| Uncommitted assertion change | The revision stays the same. The source, manifest and plan digests change. The failed check retains native exit 1. | 1 |

A focused result identifies the whole plan and lists outcomes only for the selected scope. The [acceptance rule](verification.md#decide-whether-evidence-is-complete) still requires independent observations. A verifier cannot establish its own authority by printing a digest.

## Supported checkout

Use a small standalone Git checkout with a committed HEAD, a real `.git` directory and the manifest at the worktree root. Detached HEAD is supported. The CLI checks the top level, Git directory and common directory against the resolved root. An enclosing repository, linked worktree, nested repository or redirected metadata is outside this boundary. Unset Git overrides for the directory, worktree, index, common directory, object stores and namespace. Inspection with `plan` still works without a commit or tool lookup.

Git can resolve a commit using another checkout's objects even when the top-level paths match. The CLI rejects symbolic links in Git's revision storage and an `objects/info/alternates` file, including the one created by `git clone --shared`. Use a standalone clone instead. These checks inspect the storage layout without hashing Git history.

The CLI walks **all regular working files**, including tracked edits, untracked files and ignored files. A clean Git status cannot rule out an ignored Go initializer. Generated sources, `dist/`, `vendor/`, `node_modules/`, local caches and report files count if present. Directories count in the digest even when empty. Only the root `.git/` subtree is excluded from the source digest. A symlink, special file, nested Git marker or unreadable entry makes the observation incomplete. A missing or unreadable manifest prevents plan validation in the first place and returns 2.

Keep build caches, transient coordination files and redirected reports outside the checkout. The policy deliberately accepts extra work and false alarms from unrelated file changes. See the [generated tree measurement](../docs/evidence.md#generated-files).

## Compare reports

After global setup, `check` and `verify` attach the following observations to the [execution report](execution.md#read-the-result). Digests use lowercase hexadecimal SHA-256.

| Field | Observation |
|---|---|
| `root`, `inputs.revision` | Resolved checkout path and full Git commit ID. A new commit matters even with identical files. |
| `inputs.manifestSHA256` | Exact bytes decoded from `engineering.toml`, including comments. |
| `inputs.planSHA256` | Full validated schema and ordered checks with defaults applied. The digest covers literal arguments, including empty ones. Reports omit argument values. |
| `inputs.sourceSHA256`, `inputs.files` | Digest of the working tree and number of regular files. An incomplete walk supplies no source digest. |
| `inputs.git`, `checks[].tool` | Resolved executable path, SHA-256 of its bytes and, for Git, Go and Node, the reported version. A blocked check has no tool observation. |
| `inputs.provider` | [Declared selection and initial observation](provider.md#diagnose-and-recover) when a selected check requires the provider. |
| `inputs.harnessFailure` | True when a metadata probe encounters a harness setup failure. The reason is in `issues`. |
| `inputs.issues` | Reasons the evidence cannot establish a stable run. An empty list is omitted. |

To reproduce the source digest, visit each directory in depth-first order with names sorted by bytes. Skip the root itself. Hash one line per entry using Go's `fmt` format `%q %04o %s\n` with the root-relative path, permission bits and either the file digest or `dir`. A deleted file drops out of the next walk. Timestamps, ownership and the staging state do not enter the digest.

For the plan digest use Go's `encoding/json.Marshal` on the following shape, with these field names and order, no extra whitespace or trailing newline. Checks with [named tests](tests.md) append `TestSource` and `RequiredTests` in that order after `TimeoutMS`. Provider-dependent checks append `RequiresProvider` only when true. A declared `Provider` follows `Checks` with keys `version`, `target`, `path` and `sha256` in order. This example corresponds to the baseline above.

```json
{"Schema":1,"Checks":[{"ID":"unit","Command":["/bin/true"],"After":"","TimeoutMS":60000}]}
```

## Tool and time boundaries

Before the first check the executor resolves and hashes the selected direct executables from the consumer root. It compares each eligible command at use. Blocked commands never run a version probe. It records the resolved path for both PATH lookup and explicit paths. Only Git, Go and Node have version probes (`git --version`, `go version`, `node --version`). For other direct programs the executable digest identifies the exact build. The CLI never guesses a version flag for an unknown command. Version probes are separate from the check timeout. Metadata commands have a five-second limit each, reject responses above 16 KiB and withhold unrecognized output.

Checks and probes use the resolved consumer root as their working directory and `PWD`. For example, when you enter the checkout through a symlink, `../tool` refers to the executable beside the physical checkout.

The CLI compares the source and Git observations before and after the selected checks. It checks the loaded manifest against the walk. After the last metadata probe finishes, it resolves and hashes Git and the observed check executables again. A missing identity or lasting change leaves the native outcomes visible and requires exit 3, subject to [exit precedence](execution.md#read-the-result). Probe pipe failures or descriptor exhaustion during launch require exit 4. Unconfirmed probe cleanup appears in `issues`. The original observations remain in the report. An interrupt can stop collection early.

These comparisons cannot detect every change that is reversed between observations. They assume a trusted local Git installation, toolchain and environment. They do not inventory external modules, interpreters behind scripts, subprocesses launched by wrappers, automatically selected toolchains, network services or files outside the root other than direct executables. Keep those stable and independently controlled. A consumer that relies on further material inputs needs its boundary specified before its evidence can be accepted.
