# Reproduce the clean runner

The [workflow](../.github/workflows/verification.yml) exercises two **public fixtures**. It records acceptance evidence for these examples only. It cannot authorize production selections or close a milestone.

## Identify what ran

Before relying on a run, independently review the workflow file at its exact revision and verify the [controller commit](https://github.com/stanimirivanov/vramlot-engineering/commit/706c7a05bd23ea59ed32e90c2ee255abc86f187b). Check the submitted SHA and both job results. A pull request can propose a different workflow. An altered workflow or controller needs fresh review.

The workflow checks out the pinned controller. Only the submitted platform and UI trees become consumer inputs. The controller checks each tree against Git after exporting it, creates two independent repositories with fixed commit metadata and records the submission separately. Neither consumer supplies the evaluator, baseline or native comparison logic.

| Input | Independent source |
|---|---|
| Inventory, reference examples and provider sources | [Reviewed fixture revision](https://github.com/stanimirivanov/vramlot-engineering/commit/2b7564bf83643e89a2faaf5218df208fe38ef778) |
| Executor and compatible replacement | [Recovery source](https://github.com/stanimirivanov/vramlot-engineering/pull/27) with local version stamps `v0.1.0` and `v0.2.0` |
| Evaluator | [Previously exercised candidate](https://github.com/stanimirivanov/vramlot-engineering/pull/28) with version stamp `v0.1.1-review.1` |
| Expected executable digests | [Controller selections](../cmd/vramlot-eng/runner_test.go) and the frozen UI provider pin |

The controller rebuilds the artifacts from fixed commits on the runner. It checks executable bytes before use and activates the executor with the [independent launcher](acquisition.md). The [owner and qualification records](acceptance.md) are test fixtures based on the earlier comparison exercises. Preserve actual decisions separately for any live adoption.

## Run locally

Use a clean Linux AMD64 clone with full history, Go 1.27.3, the Node 26.13.0 binary, Git, Bash, GNU tar and coreutils, curl, cmp, jq and [setpriv with Landlock](https://man7.org/linux/man-pages/man1/setpriv.1.html). Use a kernel supporting these restrictions. Start at the submitted engineering commit. For reviewing a PR, fetch the exact head first. Set the tool path to native binaries to avoid comparing a local version manager with a hosted executable.

```sh
set -eu
umask 022
export VRAMLOT_SUBMISSION=$(git rev-parse HEAD)
work=$(mktemp -d)
export VRAMLOT_EVIDENCE="$work/local"
git clone --no-local --no-checkout . "$work/controller"
cd "$work/controller"
git checkout --detach 706c7a05bd23ea59ed32e90c2ee255abc86f187b
export PATH="$(dirname "$(node -p 'process.execPath')"):$(go env GOROOT)/bin:/usr/bin:/bin"
go mod download
go mod verify
go test -tags rehearsal -count=1 -v -timeout=8m -run '^TestCleanRunner$' ./cmd/vramlot-eng
```

The default consumer reports must each pass three checks with both process exits 0. For an [approved UI addition](handoff.md#replay-an-independently-reviewed-ui-addition), require four UI checks. The separate controls job succeeds only when each negative decision exits 3 with the expected reason.

| Control | Expected reason |
|---|---|
| Integration removed, remaining checks pass locally and candidate checker prints complete | `missing-check` |
| Execution interrupted with exit 130 | `local-exit` |
| Matching replacement with no approval | `executor` |
| Submitted executable proposed as its own evaluator | `qualification` |
| Prior report replayed after a new commit | `revision` |
| Missing approved manifest | `baseline` |
| Missing report | `malformed` |

## Compare and retain evidence

Use the run ID for the reviewed head. Download both evidence sets as data. Use the reviewed controller's comparison tool.

```sh
gh run download "$run" --repo stanimirivanov/vramlot-engineering --dir "$work/hosted"
tools/compare "$work/local" "$work/hosted/evidence-consumers" "$work/hosted/evidence-controls"
```

Check `source.json` against GitHub and compare the seven `decision.json` files in `evidence-controls` with the table. The comparison tool checks both passing cases and all seven controls. It requires the same source, consumer commits, input hashes, native tool selections, obligations, tests, outcomes, provider, executor and evaluator. Paths and durations vary. Git is runner infrastructure. Compare its independently captured identity with the corresponding report on each machine and disclose any version or build difference. Each evaluator checks the actual Git executable, metadata and commit locally.

The artifacts retain stdout JSON, stderr and process exit separately for execution and acceptance, plus the observed inputs, independent authority and manifest. Withheld files in negative controls have a `withheld-` prefix. Retain the run URL, head, comparison and any discrepancies in the PR before the seven-day artifact expiry. Missing evidence, cancellation, mismatch or an unreviewed controller blocks readiness.

## Trust boundaries

The jobs run on separate ephemeral runners with empty repository permissions, anonymous public Git fetches, no publishing step and no restored or saved dependency cache. External actions are pinned to full commits following [GitHub's guidance](https://docs.github.com/en/actions/reference/security/secure-use). Review the version, action definition and permissions again before updating a pin.

Candidate processes receive an explicit environment, no workflow command paths or tokens and a fresh writable native cache. Landlock limits file writes to that directory and the null device. A probe verifies isolation before execution. The controller captures the process status and both streams outside that directory. The negative checker receives the same restrictions. Keep these exercises on isolated, credential-free machines. They allow filesystem reads and loopback operations and do not provide general containment for hostile workloads. Never run this rehearsal with deployment credentials or a trusted writable cache.
