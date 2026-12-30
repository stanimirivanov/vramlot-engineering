# Vramlot engineering architecture

**30 December 2026 · Engineering Foundation design**

[Decision register](README.md) · [Experimental evidence](evidence.md)

A contributor changes the UI client. Syntax and unit tests pass. Integration has disappeared from the submitted manifest. The harness must be able to say both **“2 of 2 declared checks passed”** and **“the required integration check is missing.”** The first statement comes from execution. The second needs an independent source of requirements. Both belong in local feedback, CI and review.

## What exists today

Two local studies demonstrated independent Go and Node fixtures, a compiled Go candidate, local acquisition, failure recovery and a separate evaluator. The corrected candidate reproduced its pinned digest and survived a second independent review for those fixtures. The first design and its first correction both exposed false successes.

The owner accepted [independent consumers](decisions/001-keep-consumers-independent.md) and [independently checked verification](decisions/002-verify-against-independent-expectations.md) for planning. [Shared execution](decisions/003-share-verification-through-an-executable.md) and [deterministic selection and recovery](decisions/004-select-artifacts-by-version-and-digest.md) govern Engineering Foundation. The design below describes the intended system. A supported implementation, hosted CI and a trusted release channel remain to be delivered. Product technology choices remain open.

## System design

Each consumer can verify a revision with its own checkout, native dependencies and selected artifacts. Engineering supplies a common executable and conformance examples. A separately selected evaluator checks the resulting evidence against an approved inventory. The integration owner assembles the handoff. The human owner decides acceptance.

```mermaid
flowchart TB
    owner["Human owner"] -->|Approves requirements and changes| baseline["Accepted inventory at a trusted revision"]
    engineering["Engineering maintainer"] -->|Builds and identifies| release["Versioned engineering artifact"]
    contributor["Contributor or agent"] -->|Changes behavior and local declarations| checkout["Consumer checkout at submitted revision"]
    release -->|Verified acquisition| executor["Selected verification executable"]
    checkout -->|Manifest and native inputs| executor
    owner -->|Approves executable identities and changes| pins["Approved selections"]
    pins -->|Consumer pin| executor
    executor -->|Runs bounded commands| native["Consumer tools and local services"]
    native -->|Outcomes and discovered tests| executor
    executor -->|Report and process status| evaluator["Independent evaluator"]
    baseline -->|Expected checks, commands and tests| evaluator
    pins -->|Trusted evaluator pin| observer["Reviewer or trusted CI controller"]
    observer -->|Selects evaluator and records inputs and status| evaluator
    evaluator -->|Agreement, failure or evidence gap| review["Review handoff"]
    review --> owner
```

The boxes describe responsibilities. The first implementation needs no hosted verification service. A local reviewer can perform the same comparison as a trusted CI process. If the evaluator or its baseline is unavailable, the contributor still gets native feedback and reports verification as incomplete.

### Ownership

| Owner | Owns and changes | Handoff |
|---|---|---|
| `vramlot-engineering` | Verification semantics, bounded execution, cancellation, normalized evidence, CLI, result contract, conformance fixtures, evaluator and engineering decisions | A compatible artifact, qualification evidence, behavior examples and recovery instructions |
| `vramlot-platform` | Shared product intent and vocabulary initially, platform capabilities, product decisions, native checks and provider artifacts | A versioned provider contract, compatible artifact and independent expected identity |
| `vramlot-ui` when needed | UI behavior, native dependencies, test definitions, provider selection and local engineering pin | A working client and evidence against the selected provider without a platform checkout or Go compiler |
| Each consuming repository | Native build configuration, test assertions, check declarations, local instructions, approved pins and rollout history | A revision-specific result and a reproducible native fallback |
| Reviewer or trusted CI controller | Independent selection of the evaluator, inventory and expected identities outside the submission | The observed inputs, process outcome and independent verdict |
| Vramlot owner | Agreed requirements with each consumer, initial selections, exact changes and exceptions | Approval bound to the reviewed revision and identities |

For example, adding a supported accessibility operation changes the UI declaration and test. Changing timeout precedence changes one engineering rule. Selecting that correction creates a separate, reversible consumer change. Neither case requires a directory convention shared across clones.

### Execution contract

The intended public interface is the installed `vramlot-eng` command. Acquisition has to work before the executable is present. Use [an explicit, verified selection](decisions/004-select-artifacts-by-version-and-digest.md) and invoke its resolved path. The consumer operations below produce local evidence. [Independent acceptance](#how-acceptance-works) is a separate invocation.

| Operation | Observable promise |
|---|---|
| `--help` and `--version` | Work outside any consumer checkout. |
| `doctor` | Diagnose missing or mismatched prerequisites without installing or repairing them. |
| `bootstrap` | Explicitly prepare declared missing inputs. Repetition on a prepared checkout preserves valid state and pins. |
| `plan` | Resolve the root and show the effective check inventory without running checks. Reject ambiguous roots, duplicate IDs, unknown settings and unsupported schemas. |
| `check unit` | Run the selected operation. A focused pass leaves all other obligations open. |
| `verify` | Run the complete local plan, bound execution and retain independent failures and blocked dependents. |

Use `--root` for explicit selection. Human output and `--format json` derive from one assessment. Emit one structured result on stdout when JSON is requested, including invalid requests. Keep child output and progress on stderr. Redact sensitive values. Missing or malformed output never proves completion.

| Exit | Meaning | Example |
|---:|---|---|
| 0 | Requested scope succeeded | All declared checks passed, or one selected check passed |
| 1 | Completed negative finding | The deliberately pinned incompatible provider fails a client assertion |
| 2 | Invalid request or configuration | Duplicate root flag or unknown manifest field |
| 3 | Execution or required evidence incomplete | An unapproved provider, missing Git identity, wrong test package or timeout |
| 4 | Harness malfunction | The harness cannot serialize or write its result |
| 130 | Handled interruption | Cancellation propagated and child cleanup attempted |

Invalid plans stop before execution. During execution, interruption takes precedence over harness malfunction, then incomplete evidence, then a completed negative finding. Preserve every individual finding and native status. An interrupted or timed-out operation must account for its children and listeners. Failure to confirm cleanup remains visible.

### How acceptance works

The **accepted inventory** identifies applicable operations, their command semantics and required test identities. Mandatory checks always apply. Conditional checks become mandatory when their documented trigger holds. The trusted evaluator resolves those triggers from the submitted change. Advisory observations such as complexity or timing are reported separately. An unknown applicability condition blocks a complete verdict.

The **execution report** describes what ran. The observer separately records the target revision, relevant working files, manifest, executable and provider digests, material native tool identities, requested scope and actual process outcome. Bind evidence to the exact submission. A new commit or changed effective input invalidates prior evidence.

1. Select the approved inventory and evaluator from outside the submitted change. Record the inventory revision and both executor and evaluator identities. Obtain initial owner approval for the inventory and pins before claiming completeness.
2. Run the selected executable in the consumer checkout. Validate the report format, command and full scope. Reconcile its native exits, test identities, totals, tool versions and input identities with the independent observations.
3. Require exit 0, a compatible result and exactly one passing outcome for each applicable requirement. Reject missing, duplicate, skipped, stale, contradictory or unknown outcomes. Surface a change to the expected inventory for review. Keep the local process result intact.
4. A reviewer examines whether the assertions establish the requested behavior. Passing the mechanical checks supports readiness for human review. Human acceptance, merge and release remain distinct events.

**Changing the inventory.** Start from the last approved consumer baseline. Show the proposed delta, including removed obligations, renamed tests, command changes and changed conditions. For a legitimate replacement, demonstrate both the old failure and the new counterexample. Record owner approval against the precise delta and revision. Evaluate against that approved combination, then make it the next baseline when integrated. Never generate the accepted inventory from the very report under review. An exception records its owner, rationale, scope and expiration. It leaves the original gap visible.

| Example | Local result | Independent disposition |
|---|---|---|
| UI drops integration | 2/2 pass, exit 0 | Missing required ID. Block readiness. |
| UI runs only unit | 1/1 pass, exit 0 | Focused feedback only. |
| Candidate also supplies a weaker evaluator | Candidate claims completeness | Use the trusted evaluator. Reject the missing integration result. |
| Provider and its pin change together | New digest matches the submitted bytes | Block readiness pending independent qualification and owner approval. |
| Correct provider path, wrong bytes | Integration blocked, exit 3 | Restore the reviewed pin. Preserve other results. |
| Correctly pinned incompatible provider | Integration assertion fails, exit 1 | Report the contract failure. |
| Root Go test replaced by same name in a child package | Native runner exits 0, assessment exits 3 | Required package-qualified identity absent. |
| Reviewed accessibility addition | New check and original checks pass | Accept complete evidence only against the approved addition and current submission. |

### Implementation boundaries

Use one Go module with two independently invocable operations. The consumer runs verification. A trusted reviewer or CI controller invokes acceptance separately with its own selection. Both invocations may use the same approved build.

[ADR-003](decisions/003-share-verification-through-an-executable.md#decision) governs independent qualification. For a compatible upgrade, use the previously trusted evaluator. For the first version or an incompatible transition, use a separately reviewed reference. A proposed evaluator must pass this qualification before it can judge submissions.

Keep `cmd/vramlot-eng` responsible for argument handling, rendering and process exit. Group behavior by capability under `internal/`. Start with a small, strictly validated, versioned declaration in `engineering.toml`. TOML is the initial encoding. Preserve the contract and plan a compatible migration if that format changes. The responsibilities below do not each need a package.

| Responsibility | Change that belongs here | Boundary |
|---|---|---|
| Discovery | Interpret a versioned manifest and select a root | No check execution, tool installation or implicit inheritance |
| Execution | Run argument arrays, enforce deadlines and release resources | Keep native configuration and assertions in the consumer |
| Native evidence | Translate actual reporter events into qualified test identities | A new reporter must survive missing, empty, skipped and substituted suites |
| Assessment | Compute check states, totals and precedence from observed outcomes | Deterministic, independent of filesystem and process APIs |
| Acceptance | Compare observations to previously approved obligations | Independently selected executable or entry point and controlled inputs |

Introduce a setting or abstraction only for a demonstrated variation. Start without a general workflow language, configurable execution graph, plugin framework or dependency injection container. Keep one owner for each shared rule. Retire superseded paths after migration and retain direct native commands for diagnosis and recovery.

### Compatibility and trust

Each pin names a version, target and SHA-256 digest of the executable bytes. Select the engineering executable and provider independently. Compare the submitted pins with the last approved selections held outside the change.

| Selection | What the reviewer or controller does |
|---|---|
| Approved, available and matching | Verify before activation and again before execution. Invoke the exact resolved path. |
| Initial selection or proposed change | Qualify in isolation using independently obtained expectations. Record origin, version, target, digest and tested revision. Obtain owner approval for that exact combination before using it for readiness. |
| Missing, altered or unapproved | Block readiness and report the gap. Keep unexpected files for diagnosis and the previous selection available for explicit recovery. Never fall back to another executable on PATH. |

A submission that changes both the provider and its digest is proposing an upgrade. Matching bytes alone leave it unapproved. The same rule applies to the evaluator. On first use, a separately reviewed reference supplies the independent check. An approval for one revision cannot authorize a different proposed change. Once integrated, the approved selection becomes the baseline for subsequent work.

**Initial delivery choices.** Target Linux AMD64. Use native Go and archive tools from a clean identified tag. Check the archive against its own trusted checksum before unpacking. Check the executable against its approved pin before activation. A repacked archive needs a new archive checksum even if the executable identity is unchanged. Exercise the unpacked executable. A clean rebuild that misses the original executable digest stops recovery.

Use explicit direct acquisition that runs without `vramlot-eng` installed. Limit it to obtaining, verifying and activating the selected artifact in an isolated path. Keep updates explicit and local. Dependency resolution, global installation management and background services are outside scope. An alternative mechanism must pass the same selection and recovery cases, including a missing installation with a conflicting PATH.

Version the engineering executable, manifest schema and result schema independently. The final experimental tag read manifest 2 and emitted result 1. Its rejection of manifest 1 is a migration warning. Specify supported combinations before releasing an implementation. Reject unknown semantics and tolerate compatible additional result fields.

For a breaking transition, qualify the reader and evaluator first. Supply a compatible artifact before changing consumers. If no version spans both formats, switch the manifest and executable pin together in one consumer change. Preserve the previous pair for rollback. Exercise the other consumer throughout. A provider version changes independently of the engineering binary.

Keep caches out of the source tree. In CI, a trusted controller selects the evaluator and accepted expectations, observes the submission and retains evidence for that revision. Run candidate commands in an isolated job without publishing credentials or privileged caches. Treat its output as data. Pin external actions to reviewed commit IDs. Keep outcome logic in the same verification contract in both environments.

### How contributors and agents use the system

Use intent-driven development to keep the actor and desired outcome visible from discovery to review. Apply specification-driven development to domain rules, external contracts, complex workflows and consequential invariants. Agree on observable behavior and counterexamples before implementation. A bounded issue can suffice for routine maintenance.

Each repository keeps a short `AGENTS.md` pointing to its own requirements, commands and review boundaries. Select pstack skills by task. A contributor without the installed skills must still be able to reproduce the smallest failure, make one bounded change, get focused feedback, then run full verification and independent assessment. The handoff identifies the revision, checks, omissions, remaining risks and recovery steps.

One coordinator sets scope, time, retries and delegation. Use one writer per coupled change and fresh context for independent review. The reviewer first inspects the intent, diff and evidence. Keep model and skill selection replaceable. Evaluate agents separately from delivery gates.

Keep durable specifications, decisions, checks and reusable playbooks in Git. Use GitHub for milestone scope, issues, dependencies and review history. A cross-repository change has one parent outcome, linked repository issues, a handoff owner and an integrated acceptance test.

## Questions the foundation must answer

- Which tracked, untracked, ignored and generated files can change each supported operation? Measure real input collection costs before broadening the trial's small-clone policy.
- Can a new contributor obtain the right artifact and an independently trusted identity without a sibling checkout? Demonstrate recovery when either is unavailable.
- Can a clean CI run reject a weakened plan or evaluator while allowing an owner-approved inventory change? Until demonstrated, hosted enforcement remains unqualified.

The first milestone uses separate reference consumers and one Linux target to answer these questions without choosing a product stack.
