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
"$cli" verify --format json
"$cli" check unit
```

Expect syntax and unit to pass in the full run. The focused run covers only unit. Both runs must report the two [required names](verification.md#first-inventory) in `client.test.mjs`.

## Change the Node entry

In the temporary manifest, replace the unit command with the following line and rerun both CLI commands.

```toml
command = ["node", "--test", "--test-isolation=none", "--test-reporter=tap", "client.test.mjs"]
```

The file entry uses a single process so that Node reports individual names. The form without `--test-isolation=none` is also recognized, but a runner that reports only the file cannot establish coverage. Each command selects one regular file at the checkout root by its exact name. Use ASCII letters, digits and underscores, with dots and hyphens allowed after the first character. End the name with `.js`, `.mjs` or `.cjs`. The executable basename must be `node`.

For a negative control, empty the test file in **the temporary checkout** and run `"$cli" check unit --format json`. Even if Node returns 0, the CLI returns 3. Restore the file from the sample commit before retrying. To add a separate local check, give it its own ID, command, source and names. A [change to accepted obligations](verification.md#what-an-approval-covers) still needs independent review.

## Read the evidence

`checks[].tests` records the source, native counts (`total`, `passed`, `failed`, `skipped`) and a `results` entry for each declared name, in declaration order. A result can be `passed`, `failed`, `skipped` or `missing`. Counts describe the reporter, so an unrelated pass can coexist with missing required names. Malformed or absent output leaves a diagnostic instead of a trusted test list. The check keeps its native exit.

Use unique nonempty names without surrounding whitespace, control characters, backslashes or `#`. A filename cannot serve as its own test. The first adapter supports flat Node TAP 13 streams with numbered subtests and the complete Node summary. It requires the exact test set. Nested suites, extra output, duplicates, skips, TODOs, cancellations, inconsistent counts and missing tests prevent a complete result. A fully reported failing test with a matching negative process result returns 1. Incomplete evidence returns 3 under the [execution precedence rules](execution.md#read-the-result).

The runner drains both streams and retains at most 1 MiB of test stdout in memory for parsing. Larger reports are incomplete. It never echoes diagnostics or undeclared test names. A reporter is evidence from the consumer. It cannot prove the quality of an assertion or supply an independent approval.
