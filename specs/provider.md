# Prepare the UI’s provider

A UI contributor needs the [provider executable](../testdata/platform/main.go), Git and Node.js. The contributor can use the installed CLI without a Go compiler or platform sources. The provider has its own version and digest. [Selecting the engineering executable](../docs/decisions/004-select-artifacts-by-version-and-digest.md) is a separate operation.

## Reproduce the handoff

For a local demonstration on Linux AMD64, start at the engineering repository root. This sets up two standalone consumers and a development CLI. A real handoff gives the UI maintainer the executable and independently reviewed identity.

```sh
demo=$(mktemp -d)
GOBIN="$demo/bin" go install ./cmd/vramlot-eng
cli="$demo/bin/vramlot-eng"
for consumer in platform ui; do
  cp -R "testdata/$consumer" "$demo/$consumer"
  git -C "$demo/$consumer" init -q
  git -C "$demo/$consumer" add .
  git -C "$demo/$consumer" -c user.name=Example -c user.email=example@example.invalid -c commit.gpgsign=false commit -qm sample
done
```

**Platform maintainer.** The fixture pin uses the platform sources at [`9b4f7e6`](https://github.com/stanimirivanov/vramlot-engineering/commit/9b4f7e6f79f6788b92e11a14ce9446153294a778) with Go 1.27.3. The first three commands also work as a native fallback without the CLI.

```sh
cd "$demo/platform"
go test -json -count=1 ./...
go vet ./...
go build -o /dev/null .
GOWORK=off GOTOOLCHAIN=local CGO_ENABLED=0 GOAMD64=v1 GOFLAGS= go build -trimpath -buildvcs=false -o "$demo/provider" .
sha256sum "$demo/provider"
```

Compare the digest with the [UI declaration](../testdata/ui/engineering.toml). A different toolchain can produce different bytes. If the digest differs, stop and obtain the matching build. Do not copy the new digest into the declaration to pass verification.

**UI maintainer.** Start with a fresh UI checkout. The first diagnosis should report `missing` and exit 3. The native syntax and unit checks work without the provider. A focused CLI unit run should also pass.

```sh
cd "$demo/ui"
"$cli" doctor --format json || test "$?" = 3
node --check client.mjs
node --test-reporter=tap client.test.mjs
"$cli" check unit
"$cli" bootstrap --from "$demo/provider"
"$cli" bootstrap
"$cli" doctor
"$cli" verify
```

Both preparation calls should show `ready` with the same digest. The second call needs no source. The UI currently declares two independent checks. Its 2/2 pass leaves [integration](verification.md#first-inventory) open.

## Declare a dependency

Use the optional `[provider]` table in schema 1. The public fields `version`, `target`, `path` and `sha256` are strings. The target is `linux/amd64`. The digest is 64 lowercase hexadecimal characters. Use a single filename inside the checkout’s `.vramlot` directory, relative to the consumer root or absolute. Version labels and filenames begin with an ASCII letter or digit and may also contain dots, underscores, plus signs and hyphens. Choose a separate filename for an upgrade to preserve the previous selection.

Set `requiresProvider = true` on each check that uses the provider. The CLI checks availability before the run, again before starting that check and at the end. The check receives the selected absolute path in `VRAMLOT_PROVIDER`, replacing any inherited value. Invoke that exact path. Neither selection nor preparation searches `PATH`. Independent checks can run with a missing or incorrect provider. The [source walk](inputs.md#supported-checkout) still includes ignored files and reports unsafe entries and changes during the run.

## Diagnose and recover

- `plan` shows the declaration without looking up files. `doctor` reads the provider and never installs it. With no declaration and no dependent checks there is nothing to prepare.
- `bootstrap --from FILE` takes an executable file supplied explicitly. Relative sources start at the consumer root. Only a missing destination permits installation. The CLI hashes the copied bytes, makes the matching copy executable and links it into place without replacing an existing entry. It checks the resulting file again. A ready installation is left alone even if a different source is supplied.
- JSON uses `provider` for planning, diagnosis and preparation, and `inputs.provider` when execution selects a dependent check. Compare the expected `pin` with the resolved `path`, observed `sha256`, `status` and any `message`. A local match establishes byte identity. [Independent qualification and approval](verification.md#qualify-an-executable) are still required for readiness.

| Observation | Result | Next step |
|---|---|---|
| Missing or unpinned provider | Exit 3 on diagnosis or a dependent run | Obtain the reviewed selection and matching executable, then prepare explicitly. |
| Wrong digest, wrong target, invalid path or non-executable file | Exit 3, existing file preserved, dependent check blocked | Preserve the unexpected file for diagnosis. Restore the last reviewed declaration and matching artifact using a separate location. |
| Completed negative assertion with complete evidence | Exit 1, native exit retained | Run the native test to inspect its assertion. Reinstalling an unchanged provider cannot resolve a contract mismatch. |

A mismatch detected before tool identification blocks the check without running a version probe. If the provider changes during the probe, the check is `incomplete` because identification has already started. Neither case launches the check. Both return 3.

Use `--root DIR` to select the consumer explicitly. Invalid command syntax, unknown fields and incorrect field types return 2. A local bootstrap does not download artifacts, change pins or publish releases.
