# When is verification complete?

**For owner review.** The proposed [first inventory](#first-inventory) and [approval rules](#what-an-approval-covers) cover the two Engineering Foundation reference consumers. Approving these examples grants no approval to an executable, product repository or release.

A UI contributor removes integration from the plan. Syntax and unit both pass. The local result is **2/2, exit 0**. The reviewer still expects three checks. **Integration is missing**, so the evidence cannot establish readiness for review.

## Decide whether evidence is complete

The executor reports what ran. The reviewer or trusted CI controller selects the evaluator and requirements outside the submission. Record the original scope, local outcomes and process exit alongside the independent verdict and its reasons.

1. **Establish authority.** Identify the consumer, target revision, approved inventory revision, applicable owner decisions and [executable selections](#qualify-an-executable). A candidate manifest, report or evaluator cannot supply its own approval.
2. **Resolve obligations.** Include every mandatory check. For each conditional check, the evaluator examines the submitted change against its documented trigger. Include it when true, record the exclusion when false and block completeness when unknown. Report advisory observations separately.
3. **Observe the run.** Independently record the checkout, revision, effective file identities, manifest digest, executable and provider digests, material native tool paths and versions, requested command, scope and actual exit. A new commit or changed effective input invalidates earlier evidence, even when Git ignores the changed file.
4. **Reconcile the report.** Require a full `verify` run with exit 0 and a readable, compatible report for those observations. Compare commands, native statuses, required test identities and totals. Require exactly one passing outcome for every applicable check and required test. Missing, duplicate, skipped, unknown, stale or contradictory evidence blocks completeness. A focused `check unit` pass answers only the focused question.

Only when all four steps succeed is the evidence **complete**. Otherwise **block readiness** and identify the failed assertion or evidence gap. Preserve every local finding and the [original exit status](../docs/engineering-architecture.md#execution-contract). If the executor never started, it has no exit to report. A human still reviews assertion quality and decides acceptance. Merge and release require separate authorization.

## First inventory

Each reference checkout on Linux AMD64 has three mandatory checks. Run them from that consumer’s root. Counts such as 3/3 refer to checks. Each listed test must also pass in its named file or package.

| Consumer | Check | Native command | Required behavior or test identity |
|---|---|---|---|
| UI | `syntax` | `node --check client.mjs` | Syntax of the client file |
| UI | `unit` | `node --test-reporter=tap client.test.mjs` | TAP tests `sorts the collection without changing availability` and `refuses missing values and ill-typed flags` |
| UI | `integration` | `node --test-reporter=tap integration.test.mjs` | TAP test `both provider input orders preserve availability` against the selected provider |
| Platform | `unit` | `go test -json -count=1 ./...` | Complete Go events for `TestResources` in the root package `example.invalid/platform` |
| Platform | `vet` | `go vet ./...` | Analysis of the module’s packages |
| Platform | `build` | `go build -o /dev/null .` | Build of the root provider |

The [local executor](execution.md) runs declared commands. The [UI fixture](tests.md) covers syntax, unit and [loopback integration](provider.md#verify-the-client-contract). The [platform fixture](tests.md#try-the-go-provider) covers unit, vet and build. Use [independent acceptance](acceptance.md) to compare a run with the reviewed inventory or the [review exercises](../testdata/acceptance/cases.md) to test the rule by hand.

## What an approval covers

Keep the owner’s decision available to the reviewer independently of the submission. Identify the owner, consumer, reviewed revision, inventory version and exact subject of the decision.

- **First inventory.** The consumer and Vramlot owner review the check IDs, command semantics, test identities and applicability together. Record explicit owner approval of that inventory for the initial revision. Without it, even a successful full run lacks a baseline.
- **Change.** Compare against the last approved, integrated baseline. Show additions, removals, renames, command changes and trigger changes. For a replacement, demonstrate the old failure and the counterexample the new check catches. Keep enforcing the baseline. An unapproved inventory change blocks readiness even if all existing checks pass. Once the owner approves the exact delta against that baseline for the submitted revision, evaluate that revision against the baseline plus the delta. A different proposal or revision needs new approval.
- **Exception.** Record the owner, rationale, affected requirement, revision, permitted action and expiry or removal condition. Report the gap and exception together. It cannot turn a missing check into a pass or change the inventory. Outside its scope or after expiry it grants no permission.

On integration, the approved inventory and selections become the baseline for subsequent work. An abandoned proposal changes nothing. A baseline can carry forward across submissions. Evidence from a run cannot.

## Qualify an executable

The consumer selects its executor and any required provider. The reviewer selects the evaluator independently. Compare each pin with its externally approved selection and record each role even when two roles use the same build. A pin identifies the version, target and SHA-256 digest of the executable bytes. Check archive integrity separately when applicable.

**Choose the comparison.** For a compatible engineering upgrade use the previously trusted evaluator. For the first executor or evaluator, or an incompatible transition, the reviewer selects a separately reviewed reference from outside the proposal. For example, freeze the inputs and expected verdicts from an independently reviewed revision of the [exercises](../testdata/acceptance/cases.md). Record the reference revision, reviewer and review evidence before testing the candidate. Without an independent reference, qualification stops.

**Qualify each proposed role in isolation.** A build used in both engineering roles must satisfy both comparisons.

| Role | Independent comparison |
|---|---|
| Executor | Compare its report, check outcomes and process exit with the reference’s local results. Include a passing run, a failing assertion and incomplete evidence. |
| Evaluator | Run the [four required cases](../testdata/acceptance/cases.md#what-ran) separately. Require a complete verdict for `UI` and a blocked verdict for each of `Omission`, `Command` and `Replay`. Compare each verdict and its reason with the independent reference, even when the submission supplies a weaker evaluator. |
| Provider | Compare actual responses with independently established expectations for the selected provider contract. |

A missing comparison or a disagreement blocks qualification. Record origin, version, target, digest, tested revision and results. Obtain owner approval of that exact selection and change. A matching digest alone establishes only the identity of the bytes.

**Use the approved selection.** Verify the bytes before activation and again before execution. Invoke the exact resolved path. Missing, altered or unapproved selections block readiness. Preserve unexpected files and the previous working selection for explicit recovery. Never substitute another executable from `PATH`.

Apply the [acceptance rule](../docs/engineering-architecture.md#how-acceptance-works) with [ADR-002 on independent expectations](../docs/decisions/002-verify-against-independent-expectations.md#decision), [ADR-003 on evaluator selection](../docs/decisions/003-share-verification-through-an-executable.md#decision) and [ADR-004 on artifact selection](../docs/decisions/004-select-artifacts-by-version-and-digest.md#decision).
