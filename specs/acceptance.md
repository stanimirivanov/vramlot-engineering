# Evaluate a verification report

The consumer runs `verify`. A reviewer or trusted controller runs `accept` with a separately selected executable and a protected review directory. An exit 0 from the first process can coexist with exit 3 from the second. For example, a submission can delete integration and pass both remaining checks. The reviewer still requires integration.

## Try the controls

From the engineering checkout, follow the [test prerequisites](../CONTRIBUTING.md#check-the-change) and run the installed-binary exercises.

```sh
go test -count=1 -v -run '^TestAcceptance' ./cmd/vramlot-eng
```

The [test controller](../cmd/vramlot-eng/accept_test.go) uses temporary checkouts, a simulated owner and the [reference verdicts](../testdata/acceptance/expected.md). It exercises the real local CLI and evaluator. It accepts both complete reports, rejects ten mutations per consumer and rejects a stale UI provider identity. It also exercises a weakened checker, a missing baseline, a changed command, a replay, a conditional addition and an expired exception. These controls do not approve any real build.

## Prepare a review

Use a standalone checkout on Linux AMD64. Identify the target revision and the [approved inventory](verification.md#what-an-approval-covers) for that consumer. Keep the evaluator, review directory, Git and the observer under reviewer control. Isolate candidate commands so they cannot write to those resources. The evaluator checks the directory boundary and file identities. Its caller establishes provenance and protects the files. A separate path alone cannot establish trust.

The submitted checkout must contain a regular [engineering.pin](acquisition.md) matching the effective executor selection byte for byte. The evaluator checks the file independently of the launcher. An older executor can supply a compatible report. Upgrade the trusted evaluator before relying on this pin check.

| Reviewer-controlled input | Source |
|---|---|
| `engineering.toml` | Exact approved inventory, including full argument arrays, test requirements, dependencies, time limits and any provider selection. Obtain it from the approved baseline revision. |
| `authority.json` | Owner’s approved inventory digest, executor and evaluator selections, independent qualification record and any revision-specific decisions. |
| `observation.json` | Independent controller observations of the submitted run. |
| `report.json` | Exact stdout of the submitted executor. Treat these bytes as untrusted. Keep stderr separately. |

These filenames are relative to the review directory. Use regular files. Each JSON file contains one UTF-8 object up to 8 MiB. Duplicate keys, nulls and missing required fields fail validation. Keep review metadata at schema 1 with the exact field names below. The evaluator tolerates additional compatible execution result fields.

### Bind decisions to identities

The following example shows the shape of `authority.json`. Replace the placeholders with reviewed values. Executable digests cover unpacked bytes. The executor and evaluator can use the same approved build. Their selection and qualification are distinct decisions.

```json
{
  "schemaVersion": 1,
  "consumer": "ui",
  "owner": "<decision owner>",
  "baselineRevision": "<approved baseline commit>",
  "inventorySHA256": "<digest of the reviewed engineering.toml>",
  "executor": {"version":"<version>", "target":"linux/amd64", "sha256":"<executor digest>"},
  "evaluator": {"version":"<version>", "target":"linux/amd64", "sha256":"<evaluator digest>"},
  "qualification": {
    "kind": "reviewedReference",
    "reviewer": "<independent reviewer>",
    "revision": "<reviewed reference revision>",
    "referenceSHA256": "<reference digest>",
    "candidateSHA256": "<evaluator digest>",
    "comparisons": {"UI":"complete", "Omission":"missing-check", "Command":"command", "Replay":"revision"}
  }
}
```

Before approving a proposed evaluator, run the [four comparisons](verification.md#qualify-an-executable) against a previously approved evaluator (`approvedEvaluator`) or a separately reviewed reference (`reviewedReference`). Freeze the reference before the trial. Use its digest, revision and reviewer.

In an isolated trial directory, record the proposed evaluator pin and omit `qualification`. Replay the same four inputs through the candidate using the following command for each case.

```sh
"$candidate" accept --trial --root "$checkout" --review "$trial" --format json
```

Trials return 3 even for a match. Require `trial: true`, `complete: false` and the expected `reason` for each case. Record the observed reasons and retain the trial results for the owner. A checker that counts IDs can miss both a substituted command and a replay. Either disagreement disqualifies it.

The independent reviewer records the successful trial for the exact proposed bytes. The evaluator checks that record and identifies its own running executable. It cannot certify the authenticity of the record or run its own qualification. Never take the decision, reference, evaluator path or baseline from the submission. A matching pin needs the [separate approval and recovery process](../docs/decisions/004-select-artifacts-by-version-and-digest.md).

### Observe the execution

The controller records the resolved executor path, version and SHA-256 before launch and verifies its pin. Capture Git and each direct tool under its literal executable name with resolved path, digest and native version. Preserve the effective files through evaluation, including ignored files and the prepared provider. Capture the requested command, actual process exit and checked-out revision independently. Do not copy observations out of the report.

```json
{
  "schemaVersion": 1,
  "consumer": "ui",
  "command": "verify",
  "revision": "<submitted commit>",
  "snapshot": {"root":"<checkout>", "manifestSHA256":"<manifest digest>", "sourceSHA256":"<source digest>", "providerSHA256":"<provider digest>"},
  "exitCode": 0,
  "executor": {"path":"<absolute path>", "version":"<version>", "sha256":"<digest>"},
  "git": {"path":"<absolute path>", "version":"<git --version>", "sha256":"<digest>"},
  "tools": {
    "node": {"path":"<absolute path>", "version":"<node --version>", "sha256":"<digest>"}
  }
}
```

Before launching the executor, run `"$observer" observe --root "$checkout" --format json` using an independently selected build. Require exit 0. Copy the entire `snapshot` object into the observation. It records the physical checkout path, manifest and source digests, and the provider digest when present. Observation reads files without running checks or installing inputs.

For the platform use `go` and the output of `go version`. Trim the trailing newline. If no executor started, omit `exitCode`. Use a controlled PATH with the same direct tools and Git when evaluating. The evaluator resolves the tools, checks their bytes and reobserves [the working tree, manifest, plan, Git and provider](inputs.md#compare-reports). It runs Git metadata probes. It never runs the consumer checks or a checker supplied by the submission.

## Decide applicability

For a separately reviewed addition, put a schema-1 manifest containing only the added checks at `addition/engineering.toml` under the review directory. Include an `addition` object in `authority.json` with `owner`, `revision` (the exact submitted commit) and `inventorySHA256` for that file. Keep the approved baseline unchanged. Duplicate IDs and provider changes in the addition are invalid. After integration, record the newly approved baseline separately.

An optional `whenChanged` names one root-relative path, for example `view.mjs`. After integration, retain a trigger in the baseline approval with `"conditions":{"accessibility":"view.mjs"}`. The reviewer supplies the complete `changedFiles` array in `observation.json` from comparison with the approved base. Use canonical relative paths. An absent or invalid comparison blocks acceptance. If the file changed the conditional checks are mandatory. Otherwise the verdict records the exclusion. Checks without a trigger always apply.

An optional `exception` in `authority.json` records `owner`, `revision`, `requirement` (the omitted check ID), `action`, `rationale` and `until` (RFC 3339). The reviewer can see whether the permission applies to that omission or has expired. An exception never fills a missing result.

## Invoke the evaluator

From the trusted controller, use the exact approved evaluator path and explicit absolute directories.

```sh
"$evaluator" accept --root "$checkout" --review "$review" --format json
```

Keep the verdict alongside the original report and process status. Inspect `acceptance.complete`, `reason`, `detail`, `localExit`, the target and baseline revisions, and both executable identities. The evaluator returns 0 for complete evidence and 3 for a blocked verdict. Invalid command syntax returns 2. Interruption and output failures follow the [execution precedence rules](execution.md#read-the-result). A complete verdict supports human review. It grants no release or deployment authority.

## Approve a compatible executor change

Use the previously approved evaluator and the original `executor` and `evaluator` in the protected authority. A matching replacement must initially fail with reason `executor`. Keep the old binary and manifest. The [acquisition procedure](acquisition.md) explains how to exercise the proposal in isolation.

Compare the proposed executor and the approved reference on identical passing, failing and incomplete inputs. Compare check IDs, outcomes, native exits, report totals and process exits. Retain the actual reports. Only after independent qualification and an owner decision for this exact consumer revision can the controller add an `executorChange` object to the authority.

```json
{
  "owner": "<decision maker>",
  "reviewer": "<independent reviewer>",
  "revision": "<full submitted consumer commit>",
  "origin": "<reviewed source and build evidence>",
  "pin": {"version":"<proposed version>","target":"linux/amd64","sha256":"<proposed executable digest>"},
  "referenceSHA256": "<approved evaluator digest>",
  "comparisons": {"passed":0,"failed":1,"incomplete":3}
}
```

The controller binds this record to the exact reviewed bytes. Compare the working selection with the independent pin and observe the actual executor before invoking it. The evaluator checks the decision, comparison outcomes, observed identity, file digest and revision. A different revision needs a fresh decision. Older evaluators reject the additional authority field. Qualify an evaluator supporting this format before using it for an executor upgrade. Keep the submitted executor out of evaluator selection.
