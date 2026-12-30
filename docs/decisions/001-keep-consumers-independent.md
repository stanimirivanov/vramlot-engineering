# ADR-001. Keep each consumer independently verifiable

**Status** Accepted for planning

**Date** 2026-12-30

**Basis** Approved engineering intent and [consumer trials](../evidence.md#ownership-and-maintenance)

## Context

A UI change should be possible with only a UI checkout. A correction to timeout classification should have a single owner and reach each consumer when that consumer is ready. A shared source checkout would make local state and repository layout part of the build contract. Copying a runner would give every consumer a separate implementation of the same rule.

## Decision

Keep platform and UI in independently delivered repositories. Give shared engineering rules and conformance examples one engineering owner. Each consumer owns its commands, native dependencies, required behavior and choice of compatible engineering version. A consumer obtains cross-repository inputs as identified artifacts.

A clean checkout must work without another source tree. Make the consumer's choice of engineering version explicit and reversible. A change spanning repositories has one end-to-end outcome, a named integration owner, linked changes and a compatibility test. Each repository can still review, deliver and reverse its own part.

## Alternatives and rationale

- A single repository would simplify atomic edits. It would also let a UI check acquire an accidental dependency on the provider source or compiler. Independent operation is a deliberate project constraint.
- Completely independent tooling would maximize local discretion. The third-consumer trial copied the whole runner, exposing the future cost of a shared correction.
- A centrally managed workflow could enforce one version everywhere. A shared rollout would remove the independent adoption and recovery demonstrated in the upgrade trial.

## Consequences

The platform owns its provider artifact contract. The UI owns its expectations of that artifact. The engineering owner maintains reusable behavior and compatibility examples. The human owner resolves disagreements over required behavior.

A breaking change costs an explicit transition. Deliver a compatible producer first, let consumers move one at a time and retire the previous form only when rollback is safe. Run an isolated-checkout test and reverse one consumer while the other stays pinned.

## Reconsider when

Revisit the repository boundary if repeated changes genuinely require atomic delivery across consumers and measured coordination costs exceed the benefit of independent operation. Adding a third consumer alone is consistent with this decision.

[Decision register](../README.md)
