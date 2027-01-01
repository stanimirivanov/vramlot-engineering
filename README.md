# Vramlot Engineering

This repository defines how Vramlot repositories verify a change and share evidence for review. Each consumer owns its native build, tests and product assertions. Engineering owns the common execution rules and the way an independent reviewer checks completeness.

**Current state** — The development build can inspect a plan, prepare a provider, run checks and evaluate a report against reviewer-controlled expectations. A local pass covers only the requested checks. Reviewers can build and recover a tagged candidate. Each consumer can acquire its own verified CLI. A hosted rehearsal exercises both example consumers and rejects incomplete evidence.

## Start here

To work on an issue, follow the [contributor guide](CONTRIBUTING.md) from scope through review. Agents start with the [repository instructions](AGENTS.md). Both use the same local checks and review process.

| Question | Read |
|---|---|
| How do I install a local build and inspect a plan? | [Try the CLI](specs/plan.md#try-it) and check [supported versions](specs/plan.md#supported-versions) |
| How do I verify a tagged build and recover the same bytes? | [Build, test and recover the executable](specs/release.md) |
| How do I install a specific build or reverse an upgrade? | [Acquire and select the CLI](specs/acquisition.md) |
| How do I reproduce the hosted controls? | [Compare a local run with hosted evidence](specs/runner.md) |
| How do I hand off a UI-only change? | [Contributor walkthrough](specs/contributor.md) |
| How do I run the independent review? | [Coordinator and reviewer checklist](specs/handoff.md) |
| How do I run a check or diagnose a failed verification? | [Run a consumer](specs/execution.md) and [interpret the result](specs/execution.md#read-the-result) |
| Can a 2/2 pass leave a required check open? | [Completeness rule](specs/verification.md#decide-whether-evidence-is-complete) and [review exercises](testdata/acceptance/cases.md) |
| How can I assess a submitted report independently? | [Prepare the reviewer inputs and run acceptance](specs/acceptance.md) |
| Why did passing checks return exit 3? | [Check the inputs](specs/inputs.md) and [reproduce the four local results](specs/inputs.md#reproduce-the-four-local-results) |
| Did Node run the required tests? | [Try the UI fixture and compare runner entries](specs/tests.md) |
| Did Go run the test in the required package? | [Verify the standalone provider](specs/tests.md#try-the-go-provider) |
| Is the UI’s provider installed and does it match the pin? | [Diagnose and prepare the selected executable](specs/provider.md) |
| Who owns a change to the UI, platform or verification rules? | [Ownership and handoffs](docs/engineering-architecture.md#ownership) and [ADR-001 on independent consumers](docs/decisions/001-keep-consumers-independent.md) |
| Which decisions are accepted, and how can they change? | [Decision register](docs/README.md) |
| What did the experiments demonstrate? | [Evidence and limits](docs/evidence.md) |

## Two examples for reviewers

- **A required check disappears.** The remaining two checks can both pass. Apply the [approved inventory](docs/decisions/002-verify-against-independent-expectations.md) using an [independently selected evaluator](docs/decisions/003-share-verification-through-an-executable.md). The missing check still blocks readiness.
- **A change replaces an executable and updates its digest.** The new bytes can match the new digest exactly. Follow the [selection and recovery decision](docs/decisions/004-select-artifacts-by-version-and-digest.md) to qualify the change and establish its approval before relying on it.
