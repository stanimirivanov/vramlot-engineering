# Contributing to Vramlot Engineering

Start with a clone of `stanimirivanov/vramlot-engineering`, Git and the issue text. You can inspect the checkout offline. Building and testing offline also require a local Go toolchain and the module dependencies in its cache. Use GitHub to confirm current scope, dependencies and existing work before delivery.

## Bound the change

From the repository root, confirm the remote and branch, check for existing work including ignored files, then list tracked specifications.

```sh
git remote -v
git status --short --branch --ignored
git ls-files -- specs/
```

1. Read the issue’s scope, blockers, acceptance criteria and verification steps. Name the outcome and the work you will leave untouched. Use the [ownership table](docs/engineering-architecture.md#ownership) to check which repository owns each part. If a dependency is open, identify what can proceed independently.
2. Look under `specs/` for the capability and check its approval status. Start with [plan inspection](specs/plan.md), [local execution](specs/execution.md), [input identity](specs/inputs.md) or the [completeness rule and reference inventory](specs/verification.md). Record any missing requirement or pending decision. The [architecture](docs/engineering-architecture.md) describes the design. The [decision register](docs/README.md) identifies accepted constraints.
3. For routine work, use the issue and direct evidence. If a change needs a new behavior decision or would weaken a requirement, take that question to the Vramlot owner before implementing the affected part. Continue independent work within scope.

For example, an issue to explain a focused pass can be verified against the [worked examples](docs/engineering-architecture.md#how-acceptance-works). Changing which checks count as complete would require a separate decision.

## Work on the issue

For planning or review, return findings. A request to implement an issue authorizes scoped edits, checks, commits, a branch push and a pull request unless the requester sets narrower limits.

Check for an existing branch or PR first. Continue that branch for revisions. Preserve existing changes and stage only files belonging to the issue.

For new work, fetch directly into `origin/main` even if the clone normally fetches only other branches. Protect ignored files during both the switch and the fast-forward.

```sh
git fetch origin refs/heads/main:refs/remotes/origin/main &&
git switch --no-overwrite-ignore main &&
git merge --ff-only --no-overwrite-ignore --no-autostash origin/main &&
git rev-parse HEAD origin/main
```

If any command fails, stop and investigate without discarding local work. Compare the two printed commit IDs before branching. A successful merge can still leave local `main` ahead. If the IDs differ, preserve the local commits and resolve the mismatch. Only create `feature/issue-N` or `fix/issue-N` when the IDs match, using the issue number for `N`.

## Check the change

Use Go 1.24 or later and Git with `rev-parse --path-format=absolute` support. Run `go mod download` from the repository root while online to populate an empty module cache. Then check the module and exercise the installed CLI.

```sh
go mod verify
gofmt -l cmd internal testdata/consumer testdata/platform
go vet ./...
go test -count=1 ./...
```

Expect no paths from `gofmt`. The command tests install into a temporary directory and check that planning leaves a marker file absent. Execution tests build `./testdata/consumer` as a native tool for temporary checkouts. They use Linux process cleanup, a loopback listener and `/dev/full` to exercise cancellation and report failures.

Input tests create temporary Git commits with a test identity. The ignored-source regression runs a small Go program offline. Run the suite as an ordinary user to exercise the unreadable-file case. Root skips that case.

The [named test regressions](specs/tests.md) require Node.js with `--test-isolation=none` and the TAP reporter. Run `go test -count=1 -run TestNode ./cmd/vramlot-eng` for both UI runner entries.

Run `go test -count=1 -run TestGoProvider ./cmd/vramlot-eng` to exercise the [provider](specs/tests.md#try-the-go-provider) through the installed CLI. The provider has its own Go module. Run its native checks from `testdata/platform`.

Run `go test -count=1 -run TestProvider ./cmd/vramlot-eng` for [provider preparation](specs/provider.md). The tests use temporary executable fixtures and require Node to launch a child process. The sample artifact recipe separately identifies the Go version used for its digest.

Run `go test -count=1 -v -run TestIntegration ./cmd/vramlot-eng` for [loopback integration](specs/provider.md#verify-the-client-contract). The tests build a local Go provider and use a separate test double for lifecycle controls I01–I07. The interruption and concurrency cases wait for the second request, then check process exit and port release separately.

The installed CLI tests for setup failures use `strace` to deny root entry, child cleanup setup and metadata pipe creation in separate runs. They require permission to trace a child process and skip if `strace` is absent. Run `go test -count=1 -v -run 'TestExecution/global_setup_failure|TestInputs/metadata_pipe' ./cmd/vramlot-eng` to confirm the cases ran.

For [independent acceptance](specs/acceptance.md), run `go test -count=1 -v -run TestAcceptance ./cmd/vramlot-eng`. Preserve the separation between the submission and the reviewer’s expectations.

For [release recovery](specs/release.md), run `go test -count=1 -v ./cmd/vramlot-package` with Git and GNU tar. Repeat the installed CLI controls against the unpacked executable and compare a second clean build.

For [direct acquisition](specs/acquisition.md), check `bash -n tools/eng` and run `go test -count=1 -v -run '^Test(Acquisition|ExecutorChange)$' ./cmd/vramlot-eng`. Confirm that strace ran the connection denial cases.

For [runner verification](specs/runner.md), run the frozen controller separately against the submitted commit and compare the actual hosted evidence. Ordinary unit tests omit this tagged rehearsal.

For the [fresh contributor rehearsal](specs/handoff.md), keep the UI submission and owner decisions separate. Record actual results in the issue. The optional handoff uses only public fixture data.

For a documentation change, follow the affected links and headings from the README, try the reader’s task and compare the result with each acceptance criterion.

Review the staged content and check whitespace before committing.

```sh
git diff --cached
git diff --cached --check
```

After committing, inspect the complete change against the fetched base and identify the revision you tested.

```sh
git diff origin/main...HEAD
git diff --check origin/main...HEAD
git status --short --branch
git rev-parse HEAD
```

Account for any remaining local files. When verifying clean-checkout behavior, repeat the reader’s task at the submitted commit without untracked files or neighboring repositories. Record any check you could not run.

## Hand off for review

Use `[#N] <summary>` for commit and PR titles. Target `main` and start the PR body with `Closes #N`. Include the revision, scope, an observation for each acceptance criterion, checks run, omissions, remaining risks and recovery steps where relevant.

Request independent review for substantive changes. The reviewer checks the issue, complete diff and evidence against the accepted requirements. The Vramlot owner decides exceptions and final acceptance. Stop at review. Merge, release and deployment require explicit authorization.
