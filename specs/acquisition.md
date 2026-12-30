# Select the engineering CLI for one consumer

Use the reviewed [launcher](../tools/eng) from outside the consumer. It needs Linux AMD64, Bash, GNU coreutils, cmp and curl. A UI checkout needs neither Go nor an existing engineering installation. The launcher handles direct acquisition and local commands only. Keep the evaluator, reviewer records and launcher under separate control.

## Start with an independent identity

Both [platform](../testdata/platform/engineering.pin) and [UI](../testdata/ui/engineering.pin) select the same rehearsal build initially. Each `engineering.pin` has one line of three space-separated fields, terminated by LF. The fields are version, target and lowercase executable SHA-256. The UI [provider](provider.md) has its own pin in `engineering.toml`.

For the fixture, a reviewer can independently [build and recover](release.md) commit [`88e1013`](https://github.com/stanimirivanov/vramlot-engineering/commit/88e101371c246bfc32b6a034a200519308c52abc) as local tag `v0.1.0` with Go 1.27.3. See the [recovery evidence](https://github.com/stanimirivanov/vramlot-engineering/pull/27). Compare both clean builds and the reviewed record before staging the verified raw executable in a private directory available to the runner.

Generate the independent selection **on the reviewer side** from that trusted record. Keep it separate from the proposed checkout and downloads.

```sh
jq -er '[.version,.target,.executableSHA256] | join(" ")' "$record" > "$review/initial.pin"
```

A local file identifies a staging path. A loopback server tests transfer. Neither authenticates the builder. HTTPS can authenticate a server but cannot establish approval of its payload. The reviewer owns source, build and digest verification. These rehearsal pins carry no production approval.

## Install and invoke

Use a private store outside either consumer, with a trusted path, stable inputs and no untrusted writers. Set `root` to an absolute, standalone consumer checkout. Supply the reviewed launcher, external pin and a URL for the **raw executable**. Use HTTPS for a remote source. Local exercises can use a simple absolute path as below or an HTTP server on 127.0.0.1 with an explicit port. Never supply credentials in the URL.

```sh
set -eu
store=$(mktemp -d)
pin="$review/initial.pin"
url="file://$artifact"
"$launcher" "$root" "$store" "$pin" acquire "$url"
"$launcher" "$root" "$store" "$pin" run --version
"$launcher" "$root" "$store" "$pin" run plan --format=json
```

Run `doctor`, `bootstrap`, `check` or `verify` in place of `plan`. Put command options after the command. The launcher fixes the root. Only explicit `acquire` can add an executable. It verifies the consumer selection, stages a missing download, checks the bytes and reported version, then creates the digest path without overwriting existing files. Repetition checks the existing file without downloading. Each launch verifies that file again. A missing or altered file blocks execution even with another version on PATH. Preserve unexpected files and use a fresh store for recovery.

Cached acquisition and plan work offline. Full checks still require their native tools, dependencies and any prepared provider or service. A private store protects trusted inputs only when the caller actually isolates untrusted processes. Local use assumes trusted tools and source. For review, prevent candidate writes to the controller, evaluator and approved files.

## Upgrade and reverse the platform alone

1. Keep the last working pin, executable and manifest. For a compatible demonstration, repeat the isolated build at the same source with local tag `v0.2.0`. Changing the linked version changes the digest. Obtain a second reviewer pin and a separate raw artifact. Never push these fixture tags.
2. In a disposable platform checkout change only `engineering.pin`. Commit the proposal. Use its independent comparison pin and a separate trial store to exercise the exact selection. Leave the UI, provider and evaluator unchanged.
3. Compare local results with the [independently selected reference](verification.md#qualify-an-executable). Record the positive, assertion failure and incomplete report and process exit. Follow the [revision approval process](acceptance.md#approve-a-compatible-executor-change). An independently matched digest authorizes a trial only.
4. After approval, acquire the same bytes in the working store and rerun full verification under the independent evaluator. Check UI concurrently. After integration, the owner can record a new baseline. A failed trial leaves the working store available.
5. For rollback, restore the previous platform pin and compatible manifest together. Select the corresponding external record, recheck the cached bytes and rerun platform and UI. Remove the trial decision. On damage, use [exact recovery](release.md#recover-without-changing-the-pin).

## Exercise the failure paths

```sh
go test -count=1 -v -run '^Test(Acquisition|ExecutorChange)$' ./cmd/vramlot-eng
```

The [tests](../cmd/vramlot-eng/acquisition_test.go) build real executables with distinct version stamps. Temporary test identities work across Go versions. B01–B05 cover acquisition, reuse, independent selection and reversal. B06–B09 cover corrupt bytes, deletion with a competing executable on PATH and missing pins. B10–B11 inject `ENETUNREACH` into child connections with strace against a working loopback server. This simulates denied connections, without claiming a public outage. B12–B14 cover conflicting parent settings, diagnosis without installation and simultaneous invocation. The approval control uses a simulated owner and a separately installed evaluator.
