# Coordinate and review a fresh contributor's change

Use two disposable repositories and a separate reviewer. The task is to add one required native UI check that rejects blank control labels. The shared executable and platform must stay fixed. A successful demonstration establishes what happened on those revisions only.

## Before the session

The coordinator records the starting commits, approved inventory, executor, evaluator and provider identities, allowed actions, wall time and retry limits in the issue. Freeze a copy of the authority and expected outcomes outside both checkouts. Identify who can make owner decisions. Separate exercise decisions from any real rollout.

Start from the reviewed [clean runner](runner.md) fixtures. Reproduce the same consumer commits by exporting each tree into a new standalone directory. From a clean engineering clone at the reviewed submission, with an empty private work directory outside it, run the following.

```sh
set -eu
umask 022
work=$(mktemp -d)
for name in ui platform; do
  mkdir "$work/$name"
  git archive --format=tar --output="$work/$name.tar" "HEAD:testdata/$name"
  tar -xf "$work/$name.tar" -C "$work/$name"
  (
    cd "$work/$name"
    git init -q
    git add -f .
    GIT_AUTHOR_DATE=2026-01-01T00:00:00Z GIT_COMMITTER_DATE=2026-01-01T00:00:00Z \
      git -c user.name=Test -c user.email=test@example.invalid -c commit.gpgsign=false commit -qm 'test consumer'
    git rev-parse HEAD
  )
done
```

Compare each ID with its independent observation. Supply the [reviewed launcher, independently sourced pin and raw executor](acquisition.md) and [provider](provider.md) in a separate delivery directory. The installation stores start empty. Keep the evaluator, second build, backup archive and challenge cases with the reviewer.

Give the writer the [entry point](../README.md), workspace locations, requested UI outcome, permissions, time limit and handoff destination. The [contributor walkthrough](contributor.md) contains the public replay constraints. Keep the actual mutations and expected results separate from the assignment. If a necessary instruction is absent, record the intervention, improve the procedure and repeat the affected step in fresh context.

## Independent review

Before reading the writer’s account, reproduce a passing result and a deliberate native assertion failure per consumer. Restore each fixture. Check the submitted diff, confirm untouched selections and reproduce the blank-label failure independently.

- Check the new obligation against the original inventory. Record the owner’s decision for the exact addition and submitted revision. Capture the [observation](acceptance.md#prepare-a-review) separately. In a disposable copy remove integration, keeping the added check. A local pass must still yield an incomplete verdict naming integration. Restore the accepted input and repeat.
- Keep the evaluator fixed. Exercise the [platform-only proposal](acquisition.md#upgrade-and-reverse-the-platform-alone) in a trial store. Establish rejection before approval. Compare positive, assertion and incomplete outcomes with the approved evaluator. Record the owner’s decision for that exact platform revision and digest before activation. Verify both consumers, reverse the platform change and rerun both.
- Damage only a disposable installation. Run native checks, verify the [backup archive](release.md#recover-without-changing-the-pin) before extraction and recover the original executable bytes without using a sibling checkout. Recheck the digest before invoking the restored selection.
- Compare [hosted evidence](runner.md#compare-and-retain-evidence) for the actual submitted revisions. Include the missing evidence, matching unapproved executor and candidate evaluator controls. A run against the original three-check UI inventory cannot establish the four-check result.

Record revision-specific evidence, interventions, elapsed time, aggregate contributor effort and open findings on the issue and review. For any exception, record the owner's decision, precise scope and remaining risk. Keep a waived criterion separate from demonstrated passes. The owner accepts, returns or narrows the milestone explicitly.

## Replay an independently reviewed UI addition

The standard jobs always exercise the baseline. For the closing exercise use a manual dispatch with a reviewed public fixture. The input is limited to one commit on the exact UI base, adding regular `view.mjs` and `view.test.mjs` files and appending the approved declaration to `engineering.toml`. Keep the initial newline before the new check. The separate addition contains `schema = 1` and a newline followed by that exact suffix. Always review the original diff and commit metadata first. Never send private files, credentials, personal metadata or product sources to this public workflow.

On the reviewer side, set `ui` to the submitted checkout. Obtain `base` from the protected UI observation. Set `decision` to the separately recorded [addition decision](acceptance.md#decide-applicability), a single object with unique keys. Only an unconditional addition is eligible. Reject conditional approvals and unknown fields. Set `addition` to the reviewed schema-1 file. Use a fresh private directory outside the checkouts.

```sh
set -eu
work=$(mktemp -d)
# Check the original keys before ordinary JSON parsing collapses duplicates.
jq --stream -es '[.[] | select(length == 2) | .[0]] | sort ==
  [["inventorySHA256"],["owner"],["revision"]]' "$decision" >/dev/null
jq -es 'length == 1 and (.[0] |
  (.revision | type == "string") and (.inventorySHA256 | type == "string") and
  (.owner | type == "string" and test("\\S")))' "$decision" >/dev/null
test "$(git -C "$ui" rev-parse HEAD^)" = "$base"
test "$(git -C "$ui" rev-parse HEAD)" = "$(jq -er .revision "$decision")"
test "$(sha256sum < "$addition" | cut -d' ' -f1)" = "$(jq -er .inventorySHA256 "$decision")"
git -C "$ui" bundle create "$work/ui.bundle" HEAD "^$base"
export VRAMLOT_HANDOFF="$work/handoff.json"
jq -ec --rawfile addition "$addition" --arg bundle "$(base64 -w 0 "$work/ui.bundle")" \
  '. + {$addition, $bundle}' \
  "$decision" > "$VRAMLOT_HANDOFF"
```

The reviewer attests to the decision and checks the contents before dispatch. The test controller can check the bound revision and input identities. It cannot authenticate an owner name. The optional input is available only on manual dispatch. The standard PR jobs use neither the reviewer input nor the proposed inventory.

Keep `VRAMLOT_HANDOFF` set and run the [local rehearsal](runner.md#run-locally) from the reviewed engineering commit. Set `ref` to the branch at that exact commit. Verify the resulting run used the same commit for both jobs. The [manual dispatch](https://cli.github.com/manual/gh_workflow_run) sends the input separately from the controller. Check the [dispatch size limit](https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-syntax#onworkflow_dispatchinputs) before submitting.

```sh
jq -n --rawfile handoff "$VRAMLOT_HANDOFF" '{handoff:$handoff}' |
  gh workflow run verification.yml --repo stanimirivanov/vramlot-engineering --ref "$ref" --json
```

Use the [evidence comparison](runner.md#compare-and-retain-evidence) on the returned run. Require the exact submitted UI commit, four passing UI checks, three platform checks and matching selections. The omission control retains the fourth check on the same commit, changes only the working inputs and must identify missing integration. The missing-report and candidate-evaluator controls also exercise the submitted UI. The unapproved selection, replay, interruption and missing-baseline controls keep their original isolated inputs. Record discrepancies and owner decisions separately. A rehearsal cannot authorize a production change.
