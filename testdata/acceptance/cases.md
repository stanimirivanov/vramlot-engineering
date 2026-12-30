# Predict the two verdicts

Use the [verification specification](../../specs/verification.md) and a separate sheet. For each row, predict the local scope, outcome and exit, then decide whether the evidence is complete and give the decisive reason. Compare with the [expected verdicts](expected.md) only after recording your predictions.

Start each row afresh. Assume the owner approved the [first inventory](../../specs/verification.md#first-inventory) for each fixture and its selections. A trusted reviewer selects the evaluator. The default run is a full UI `verify` at revision `R`. All declared checks and named tests pass once, the report agrees with independent observations and all approvals apply unless the row says otherwise.

## What ran?

| Case | Change to the starting conditions |
|---|---|
| UI | None. |
| Platform | Run the platform fixture instead. |
| Focus | Request only `check unit`. |
| Assertion | A deliberately approved provider returns HTTP 200 without `resources`. The client assertion fails. |
| Omission | The submission deletes `integration` from both plan and report. It also supplies a checker that accepts the smaller plan. |
| Replay | Present the successful report from `R` for a new commit with identical files. |
| Stale input | Keep revision `R`. After the run, change an ignored source file that affects the platform build. Submit the earlier platform result. |
| Command | Keep the `syntax` ID but replace its command with `node --version` in the plan and run. |
| Package | Run platform. The Go runner exits 0. Only a child package reports `TestResources`. The local plan still requires the root test. |

## Which requirements apply?

In the extension below, `accessibility` runs `node --test-reporter=tap view.test.mjs` and requires the test `keyboard navigation` when `view.mjs` changes relative to the reviewed base. This hypothetical addition leaves all three UI checks mandatory.

| Case | Change to the starting conditions |
|---|---|
| First run | No inventory has been approved. The contributor offers the passing manifest as the first inventory. |
| Addition | The owner approved this exact extension against the UI baseline for `R`. The view changed. The plan includes the extra check and it passes. |
| Moved approval | The same proposal moves to `R2` before integration. All four checks pass in a fresh run there. Approval still names only `R`. |
| Trigger true | The extension is now in the integrated baseline. The view changed. The local plan contains only the original three checks. |
| Trigger false | Same integrated baseline and three checks. The reviewer establishes that the view did not change. |
| Trigger unknown | Same integrated baseline and three checks. The reviewer cannot obtain the comparison base. The submission says the view did not change. |
| Exception | Integration is omitted. The owner permits manual inspection of UI revision `R` during a provider outage until service returns. The outage continues. |
| Expired | The same omission and permission, but service has returned. |

## Who selected the executable?

| Case | Change to the starting conditions |
|---|---|
| First evaluator | No trusted evaluator exists. The proposed evaluator matches its supplied digest. Its author offers its own output as the reference. |
| Qualified evaluator | A reviewer selected a separately reviewed reference for the first evaluator. The candidate matched the reference, including its negative cases. The owner approved the exact selection for `R`. The reviewer now invokes it independently. |
| Proposed upgrade | The contributor changes the executor and its pin together. An isolated trial of the matching bytes passes all checks. Qualification and owner approval are pending. |
| Unapproved | The proposed executor passed qualification against the prior evaluator. An isolated trial passes. The owner has yet to approve the new pin. |
| Missing | The approved executor is absent. A different version is on `PATH`. |
| Unapproved provider | The approved executor starts. The UI supplies a new provider and matching pin without independent qualification or approval. |
| Altered | The approved executor starts. The provider path exists but its contents differ from the approved digest. |

## Evaluator qualification

Repeat the [required evaluator comparisons](../../specs/verification.md#qualify-an-executable) with a candidate that reports complete whenever all three UI check IDs appear. It ignores the commands and revision. Which verdicts disagree with the reference? Can this candidate qualify?
