# Expected verdicts

Compare your [predictions](cases.md) with the [completeness rule](../../specs/verification.md#decide-whether-evidence-is-complete). Each local result below is a full run unless marked focused, trial or unstarted. A blocked verdict preserves the local result.

## What ran?

| Case | Local result | Independent verdict |
|---|---|---|
| UI | 3/3 pass, exit 0 | Complete. Both unit tests and the provider assertion match. |
| Platform | 3/3 pass, exit 0 | Complete. The root test, vet and build match. |
| Focus | Focused 1/1 pass, exit 0 | Block. No full invocation. |
| Assertion | Integration fails, exit 1 | Block. The selected provider ran and the response violated the contract. |
| Omission | 2/2 pass, exit 0 | Block. The trusted evaluator still requires integration. Ignore the submitted checker’s verdict. |
| Replay | 3/3 pass at `R`, exit 0 | Block. No run for the new revision. |
| Stale input | Platform 3/3 pass before the edit, exit 0 | Block. The working inputs no longer match the report. |
| Command | 3/3 pass, exit 0 | Block. Printing a version never checks the client’s syntax. |
| Package | Native exit 0, verification incomplete, exit 3 | Block. The package-qualified root identity is missing. |

## Which requirements apply?

| Case | Local result | Independent verdict |
|---|---|---|
| First run | 3/3 pass, exit 0 | Block. The manifest cannot authorize its own inventory. |
| Addition | 4/4 pass, exit 0 | Complete against the baseline plus the approved change at `R`. |
| Moved approval | 4/4 pass at `R2`, exit 0 | Block. Fresh evidence cannot extend approval of a proposed change to another revision. |
| Trigger true | 3/3 pass, exit 0 | Block. The view changed and the required accessibility result is absent. |
| Trigger false | 3/3 pass, exit 0 | Complete. Record why accessibility does not apply. |
| Trigger unknown | 3/3 pass, exit 0 | Block. The evaluator cannot establish which checks apply. |
| Exception | 2/2 pass, exit 0 | Block completeness. Record missing integration and the limited permission for manual inspection. |
| Expired | 2/2 pass, exit 0 | Block. Integration is still missing and the permission has expired. |

## Who selected the executable?

| Case | Local result | Independent verdict |
|---|---|---|
| First evaluator | 3/3 pass, exit 0 | Block. No independent reference or approved evaluator. |
| Qualified evaluator | 3/3 pass, exit 0 | Complete. The reviewer chose the qualified and approved evaluator. |
| Proposed upgrade | Trial 3/3 pass, exit 0 | Block. Matching bytes establish neither qualification nor approval. |
| Unapproved | Trial 3/3 pass, exit 0 | Block. Qualification alone cannot authorize adoption. |
| Missing | Unstarted, no executor exit | Block. Do not run the substitute. |
| Unapproved provider | Integration blocked, exit 3 | Block. The provider selection lacks approval even though its bytes match the new pin. |
| Altered | Integration blocked, exit 3 | Block. Preserve the digest mismatch and the other results. No client assertion ran against those bytes. |

## Evaluator qualification

The [candidate that checks only IDs](cases.md#evaluator-qualification) accepts `UI` and blocks `Omission` as expected. It wrongly accepts both `Command` and `Replay`. All three IDs survive when `node --version` replaces the syntax check or when a report from another revision is reused. Either error alone disqualifies the candidate.
