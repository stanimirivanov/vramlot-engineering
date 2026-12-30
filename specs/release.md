# Recover an engineering executable

The release unit is one Linux AMD64 executable. Keep the approved `release.json` in the reviewer's records, separately from the archive and consumer proposal. Authenticate the source revision, tag, build environment and record through independent review. An archive and a checksum from the same download establish consistency only. See [ADR-004](../docs/decisions/004-select-artifacts-by-version-and-digest.md) for approval and rollback.

## Build a candidate

Use a standalone, full checkout of the reviewed tag with no ignored, untracked, staged or modified files. Use the reviewed Git, tar and Linux AMD64 Go toolchain with standard settings and a private work directory outside the clone. The tag must be a full `vMAJOR.MINOR.PATCH` with an optional prerelease suffix. Check its resolved commit against the separately selected revision. For a rehearsal, create the tag only in a disposable local clone.

```sh
set -eu
tag=v0.1.0
object=$(git show-ref --verify --hash "refs/tags/$tag")
test "$(git rev-parse "$object^{commit}")" = "$revision"
work=$(mktemp -d)
export GOWORK=off GOTOOLCHAIN=local GOENV=off GOFLAGS=
go mod download
go mod verify
go build -mod=readonly -o "$work/package" ./cmd/vramlot-package
"$work/package" build "$tag" "$work/candidate"
cat "$work/candidate/release.json"
```

The [recipe](../internal/release/build.go) compiles the Git archive of the commit with network module resolution off, CGO disabled, AMD64 v1, trimmed paths, no VCS stamping and a link-time version of `tag+fullCommit`. The output contains `vramlot-eng.tar` and a detached record of tag, revision, version, Go version, target and both SHA-256 digests. Preserve the toolchain distribution and module inputs with the build evidence. Keep the source, Git configuration, dependency cache and output parent under builder control. Run only trusted source.

A failed build or unpack leaves the requested new path absent. An existing destination is never replaced. Both operations stage privately on the destination filesystem and require Linux no-replace rename support.

## Check the archive and test the executable

Set `record` to an independently reviewed copy of the expected record and `archive` to the file being checked. For a local qualification exercise only, use the candidate record after checking the inputs above. Use jq for the examples.

```sh
"$work/package" unpack "$record" "$archive" "$work/isolated"
cli="$work/isolated/vramlot-eng"
expected=$(jq -er .executableSHA256 "$record")
version=$(jq -er .version "$record")
go test -count=1 -v -run '^Test(Execution|Acceptance.*)$' ./cmd/vramlot-eng -args \
  -package-path "$cli" -package-sha256 "$expected" -package-version "$version"
```

The unpacker checks the archive digest before reading any member, accepts one regular `vramlot-eng` and checks its digest before writing and probing the version. The archive size limit is 64 MiB. C01, C03 and C04 run in `go test -count=1 -v ./cmd/vramlot-package`. Renaming costs zero record edits. Repacking identical executable bytes requires one new reviewed archive digest. A second target would need a build environment, target-specific pin, compatible runtime and fresh native and acceptance evidence.

The command above covers C02 with the [temporary consumer](execution.md). V01 passes both checks once. V02 returns 1, retains the native failure 23 and runs the independent check. [Acceptance controls](acceptance.md#try-the-controls) include the reduced UI plan that exits 0 locally while the independent decision exits 3 for missing integration. Record the trial results and identities. Simulated approvals in these tests cannot authorize a rollout.

## Recover without changing the pin

Keep the previous selection and manifest. Quarantine damaged installations by leaving them untouched. Native checks such as `go test -count=1 ./...` in the platform checkout remain usable with their own prerequisites.

In a second independent checkout at the same tag, repeat the build with the same toolchain. Set `GOCACHE` and `GOMODCACHE` to two new empty directories before downloading and verifying the modules. A trusted file proxy can supply the module cache offline. Set `rebuilt` to the new output directory. Retain the original reviewed record and verifier.

```sh
test "$(jq -er .executableSHA256 "$rebuilt/release.json")" = "$expected"
"$work/package" unpack "$record" "$rebuilt/vramlot-eng.tar" "$work/recovered"
printf '%s  %s\n' "$expected" "$work/recovered/vramlot-eng" | sha256sum --check
```

Stop on any mismatch. Investigate changed inputs and obtain a new independently verified archive checksum for a deliberate repack. Never substitute the rebuilt executable digest for the approved one. Recheck the selected binary, restore the compatible manifest and rerun the affected consumer before resuming use. Keep the evaluator and other consumers pinned.
