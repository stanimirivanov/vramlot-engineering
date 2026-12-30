# Hand off a UI-only change

Work in the two disposable checkouts supplied by the coordinator. Add one required check that rejects a blank control label. Keep the platform, provider, shared tools and existing UI checks unchanged. Use only public fixture data and nonpersonal commit metadata. Leave publishing and review to the coordinator.

## Establish the starting state

Record the starting commits and the initial Git state including ignored files. [Acquire the CLI](acquisition.md#install-and-invoke) for each checkout in its own empty store. Compare the version, target and digest with the independent selection. Record each plan. Retain the stdout, stderr and actual exit status of each command outside the checkouts.

For the UI use the launcher variables from acquisition. Set `provider` to the absolute path of the supplied provider. The first diagnosis must report an absent provider with exit 3. Check that the checkout stays unchanged and that a second bootstrap preserves the prepared file.

```sh
set -eu
proof=$(mktemp -d)
snapshot() {
  (cd "$root" && git status --short --ignored &&
    find . -path ./.git -prune -o -printf '%p %m %s %T@\n' | sort &&
    find . -path ./.git -prune -o -type f -exec sha256sum {} + | sort)
}
snapshot > "$proof/before"
status=0
"$launcher" "$root" "$store" "$pin" run doctor --format json || status=$?
test "$status" = 3
snapshot > "$proof/after"
cmp "$proof/before" "$proof/after"
"$launcher" "$root" "$store" "$pin" run bootstrap --from "$provider"
installed="$root/.vramlot/provider-v1"
stat -c '%d %i %a %s %y %z' "$installed" > "$proof/first"
sha256sum "$installed" > "$proof/digest"
"$launcher" "$root" "$store" "$pin" run bootstrap
stat -c '%d %i %a %s %y %z' "$installed" | cmp "$proof/first" -
sha256sum -c "$proof/digest"
"$launcher" "$root" "$store" "$pin" run doctor
```

## Prepare one replayable UI commit

1. Add two regular, non-executable files. Put fixture controls in `view.mjs` and one [named native test](tests.md) in `view.test.mjs`. Exercise both whitespace and ordinary text. Demonstrate a failure with a blank label, save the evidence, then correct the input.
2. Append one check to `engineering.toml`, preserving every original byte. Begin the suffix with a newline. Use `id = "accessibility"`, `command = ["node", "--test-reporter=tap", "view.test.mjs"]`, `testSource = "view.test.mjs"` and exactly one entry in `requiredTests` matching the test name. This check is mandatory on every full run.
3. Review the diff and create one commit directly above the supplied UI base. Include only those three files. Use a fixture identity such as `Test <test@example.invalid>` for author and committer. Check the commit metadata. Record the exact revision.
4. Give the reviewer a separate file containing `schema = 1` followed by LF and the exact appended suffix, including its initial newline. Supply its SHA-256 and the UI revision for the [addition decision](acceptance.md#decide-applicability). A local pass cannot authorize the change.
5. On the submitted revision run the native command, then `check accessibility` and full `verify` via the launcher. Run full platform verification with its own inputs. Confirm the original selections and provider digest. Record which checks were mandatory or triggered and which commands remain available during recovery.

Seal the account until the independent reruns finish. Include exact revisions and pins, command scopes, failure and recovery evidence, retries, elapsed time, limitations and pending decisions. Separate local outcomes from any independent verdict.
