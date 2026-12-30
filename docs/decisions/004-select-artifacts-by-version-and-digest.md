# ADR-004. Require deterministic artifact selection and independent recovery

**Status** Accepted for Engineering Foundation by the Vramlot owner

**Date** 2026-12-30

**Drivers** Independent rollback, reproducible diagnosis and the [combined acquisition failure](../evidence.md#supply-and-integration)

## Context

A tool manager selected the correct version when both versions were installed. With the pinned version absent and another version on the search path, the same configuration warned, ran the other version and returned 0. In another trial, an executable provider existed at the expected location but contained different bytes.

Both failures undermine the meaning of an otherwise valid report. If a submission supplies a file and its checksum, agreement between them leaves the approval question open.

## Decision

Pin each executable by version, target and SHA-256 digest of the bytes that will run. The engineering executable and provider have separate pins. The reviewer controls the evaluator selection under [ADR-003](003-share-verification-through-an-executable.md). Verify archive integrity separately when an archive is used. Repacking the same executable preserves its identity.

An approved selection is eligible for normal verification. A change to a pin is a proposal, even when the replacement matches its new digest. Independently qualify the artifact and obtain owner approval for the exact change before it can count toward readiness. An initial selection requires the same approval. Missing, altered or unapproved selections prevent a complete verdict. Preserve the last working selection.

Acquisition must work without the engineering executable installed. Only explicit preparation can install missing inputs. Isolate selections, verify before activation and again before execution, and run the exact resolved path. Preserve unexpected files for diagnosis. Keep native commands available during recovery.

The affected consumer’s maintainer owns recovery. They restore the last approved pin, executable and compatible manifest, then verify the executable against the pin before running it. They rerun the consumer’s checks and confirm that other consumers’ selections remain unchanged.

## Alternatives and rationale

- Floating selection or PATH fallback can make a failing installation look successful. This violates the version contract.
- Pinning the archive alone couples recovery to packaging metadata. The [packaging trials](../evidence.md#supply-and-integration) produced different archives containing identical executable bytes.
- Accepting any matching pin from the submission would let a change supply both the replacement and its own authorization. An independently approved selection makes upgrades reviewable at the cost of an approval step.

## Consequences

Engineering owns qualification evidence and a recovery recipe. Consumers own adoption. The trusted controller compares proposed pins with the last approved selection and records the reviewed revision, artifact identity and approval. Keep the prior selection usable through a failed upgrade. The [initial acquisition and packaging choices](../engineering-architecture.md#compatibility-and-trust) are replaceable.

A clean rebuild is a recovery test. It cannot authorize a different digest. Distinguish an unavailable, unapproved or altered provider from a deliberately pinned provider whose response fails an assertion. The former yields incomplete evidence. The latter is a completed negative finding.

## Reconsider when

Revisit the decision if consumers need an identity beyond a single executable or independent rollback ceases to be possible. An alternative installer or packager can be adopted under this decision if it preserves the same approval, selection and recovery guarantees. Keep the combined missing-version and wrong-PATH case through any migration.

[Decision register](../README.md)
