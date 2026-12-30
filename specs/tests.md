# Verify named tests

An empty JavaScript file can earn a passing file result. To require named tests, add both `testSource` and `requiredTests` to a check. They are public evidence, part of the effective plan and visible in both output formats. Older development builds reject these keys. Upgrade the CLI first.

## Try the UI fixture

From the engineering checkout on Linux AMD64, build the CLI once and copy the [UI](../testdata/ui/engineering.toml) to its own checkout. The UI needs Git and Node.js (tested with Node 26). It has no package installation step or Go dependency.

```sh
demo=$(mktemp -d)
GOBIN="$demo/bin" go install ./cmd/vramlot-eng
cli="$demo/bin/vramlot-eng"
cp -R testdata/ui "$demo/ui"
cd "$demo/ui"
git init -q
git add .
git -c user.name=Example -c user.email=example@example.invalid -c commit.gpgsign=false commit -qm sample
node --check client.mjs
node --test-reporter=tap client.test.mjs
node --test --test-isolation=none --test-reporter=tap client.test.mjs
"$cli" verify --format json || test "$?" = 3
"$cli" check unit
```

Expect syntax and unit to pass. In a fresh checkout the missing provider blocks integration, so the full run returns 3. The focused unit run returns 0. Both runs must report the two [required names](verification.md#first-inventory) in `client.test.mjs`. For a full 3/3 pass, [prepare the selected provider](provider.md#reproduce-the-handoff).

## Change the Node entry

In the temporary manifest, replace the unit command with the following line and rerun both CLI commands.

```toml
command = ["node", "--test", "--test-isolation=none", "--test-reporter=tap", "client.test.mjs"]
```

The file entry uses a single process so that Node reports individual names. The form without `--test-isolation=none` is also recognized, but a runner that reports only the file cannot establish coverage. Each command selects one regular file at the checkout root by its exact name. Use ASCII letters, digits and underscores, with dots and hyphens allowed after the first character. End the name with `.js`, `.mjs` or `.cjs`. The executable basename must be `node`.

For a negative control, empty the test file in **the temporary checkout** and run `"$cli" check unit --format json`. Even if Node returns 0, the CLI returns 3. Restore the file from the sample commit before retrying. To add a separate local check, give it its own ID, command, source and names. A [change to accepted obligations](verification.md#what-an-approval-covers) still needs independent review.

## Try the Go provider

Start at the engineering repository root on Linux AMD64 with Git and Go 1.24 or later. Copy only the [platform module](../testdata/platform/engineering.toml). The three native checks work without the engineering CLI, Node or UI sources.

```sh
demo=$(mktemp -d)
GOBIN="$demo/bin" go install ./cmd/vramlot-eng
cli="$demo/bin/vramlot-eng"
cp -R testdata/platform "$demo/platform"
cd "$demo/platform"
git init -q
git add .
git -c user.name=Example -c user.email=example@example.invalid -c commit.gpgsign=false commit -qm sample
go test -json -count=1 ./...
go vet ./...
go build -o /dev/null .
"$cli" verify --format json
```

Expect 3/3 passed. The [native test](../testdata/platform/main_test.go) checks the JSON from `GET /resources` in both the default and reverse orders. To inspect it manually, use `go run .` and append `/resources` or `/resources?order=reverse` to the printed loopback URL. Stop the server with Ctrl+C.

The unit check pairs `testSource = "example.invalid/platform"` with `requiredTests = ["TestResources"]`. For a single-package run replace `"./..."` in the unit command with `"."` or omit that final argument. Keep the executable basename `go` and arguments `test -json -count=1` in that order. Both forms require the same package and test. Only the recursive command covers the [first inventory](verification.md#first-inventory).

The source must match the module path in the checkout’s regular `go.mod` file (up to 1 MiB). A passing child test named `TestResources` cannot fill a missing root result, even if the module is renamed so that the child takes the original import path.

Go reports one JSON event per line. Each observed package needs a start and a final outcome, and each test run needs a matching outcome in that package. Counts describe the root package. A recursive run reports failing child tests separately in `failedChildTests` and returns 1 for a fully reported assertion failure. A skipped test, unfinished package or inconsistent outcome makes the run incomplete. A package without test files contributes no tests.

## Read the evidence

`checks[].tests` records the source, native counts (`total`, `passed`, `failed`, `skipped`) and a `results` entry for each declared name, in declaration order. A result can be `passed`, `failed`, `skipped` or `missing`. Counts describe the reporter, so an unrelated pass can coexist with missing required names. Malformed or absent output leaves a diagnostic instead of a trusted test list. The check keeps its native exit.

Use unique nonempty names without surrounding whitespace, control characters, backslashes or `#`. A filename cannot serve as its own test. The first adapter supports flat Node TAP 13 streams with numbered subtests and the complete Node summary. It requires the exact test set. Nested suites, extra output, duplicates, skips, TODOs, cancellations, inconsistent counts and missing tests prevent a complete result. A fully reported failing test with a matching negative process result returns 1. Incomplete evidence returns 3 under the [execution precedence rules](execution.md#read-the-result).

The runner drains both streams and retains at most 1 MiB of test stdout in memory for parsing. Larger reports are incomplete. It never echoes diagnostics or undeclared test names. A reporter is evidence from the consumer. It cannot prove the quality of an assertion or supply an independent approval.
