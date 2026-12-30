# ADR-002. Verify completeness against independent expectations

**Status** Accepted for planning

**Date** 2026-12-30

**Basis** Owner agreement after the [verification integrity study](../evidence.md#verification-integrity)

## Context

A contributor removed integration from a three-check plan. The remaining two checks passed and the process returned 0. Every statement about the smaller plan was true. The report could no longer answer whether the agreed work was complete.

The same problem appeared inside test runners. A passing file could contain no tests. A passing Go test could belong to the wrong package. Review must be able to distinguish a completed negative finding, missing evidence and a change to the obligation itself.

## Decision

Give the executor authority to report what happened. Give an independent evaluator responsibility for judging whether that evidence satisfies the accepted obligations. The human owner decides whether to approve an obligation change or exception.

The evaluator obtains the approved inventory independently of the submitted change. It also obtains the actual target revision, relevant input identities, executable selection and observed process outcome independently of the report. Require a full successful invocation and exactly one passing result for each applicable requirement. Reject absent, stale, contradictory or incompatible evidence. A focused pass is useful feedback for its selected scope.

Changes to the inventory must be visible to the owner. Evaluate the original obligation until a reviewed replacement is explicitly bound to the change. Preserve evidence of any exception, its scope and its expiry or removal condition.

## Alternatives and rationale

- Trusting only exit status is inexpensive. It accepted the two-check reduction and an empty suite.
- Comparing the report to the manifest in the same change detects dropped results. It misses a coordinated removal from both.
- Duplicating every product assertion in an independent suite would provide another signal at high maintenance cost. Protect the inventory and consequential counterexamples. Review the quality of assertions separately.

## Consequences

A green process can accompany an incomplete handoff. Report both outcomes and explain the difference. A missing baseline prevents a completeness claim. A new consumer needs an owner-reviewed initial inventory.

The evaluator may share a versioned evidence format. Its accepted inputs and decision procedure must remain outside the candidate's control. Confirm the separation by removing a mandatory check, changing its command and replaying evidence from another revision. All three must prevent readiness.

## Reconsider when

Change the enforcement mechanism if another one rejects the same counterexamples at lower cost. Reopen the constraint itself only with an explicit owner decision on the risk of undetected omissions.

[Decision register](../README.md)
