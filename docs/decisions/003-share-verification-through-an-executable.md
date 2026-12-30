# ADR-003. Share engineering verification through a versioned executable

**Status** Accepted for Engineering Foundation by the Vramlot owner

**Date** 2026-12-30

**Drivers** [Consumer autonomy](001-keep-consumers-independent.md), [independent acceptance](002-verify-against-independent-expectations.md) and [maintenance costs](../evidence.md#ownership-and-maintenance)

## Context

The same timeout must have the same meaning in platform and UI. Native commands remain the best place to express how each stack builds and tests. The UI should not need a Go compiler to run the engineering tool. An engineer must also be able to diagnose a broken harness with native operations.

## Decision

Deliver a versioned `vramlot-eng` executable over consumer-owned native commands. Engineering owns plan validation, bounded execution, cancellation, evidence collection and normalization, and deterministic assessment. Consumers own build and test configuration, dependency graphs, product assertions and the requirements they agree with the owner. A small, strictly validated, versioned declaration connects them.

Keep execution and acceptance separately invocable in one Go module. A consumer selects its executor. A reviewer or trusted CI controller selects the evaluator and approved inventory from outside the submitted change. The two invocations may use the same approved build. An upgrade under review cannot select the evaluator that qualifies it. Use the previously trusted evaluator for compatible upgrades. Use a separately reviewed reference for the first version or an incompatible transition. Record both executable identities and both verdicts.

Start with concrete operations behind a thin CLI. Add abstractions only for demonstrated variations. Keep workflow scheduling, plugin frameworks, general dependency injection and configurable execution graphs out of the initial design. The initial [format](../engineering-architecture.md#implementation-boundaries) and [distribution target](../engineering-architecture.md#compatibility-and-trust) can change while this division of responsibility holds.

## Alternatives and rationale

- Local adapters work for one stack. The timeout trial needed edits in both native consumers. One shared correction reached each consumer when it adopted the fixed build. The native platform started with fewer capabilities, so the trial gives limited evidence about maintenance cost.
- A shared Go library would work for Go callers. Other consumers would need language bindings or wrappers plus a way to build them.
- A remotely hosted verification service would centralize upgrades. It would also add availability, source transfer and access-control concerns to a local operation.
- Separate repositories for execution and acceptance would add a release coordination step. Independent selection within one module preserves the reviewer's authority. Shared defects remain possible, so qualify both roles with external examples.

## Consequences

A bug can affect every consumer that selects a build. Keep [independent selections and recovery](004-select-artifacts-by-version-and-digest.md), native commands and conformance tests against the installed binary. Demonstrate that a change removing integration and weakening its own evaluator still fails independent review.

The [integrity work](../evidence.md#verification-integrity) added 257 non-test lines to the corrected starting point. Require a concrete failure before adding another parser, configuration option or package. Keep reporter-specific evidence extraction near the adapter. A reusable status rule must be testable without running the native tool.

## Reconsider when

Reassess the executable if a supported consumer needs custom wrapper logic for an already supported operation, the common implementation accumulates product branches, or an alternative meets the same evidence and recovery cases with less maintained code. Measure adoption effort before expanding the target matrix.

[Decision register](../README.md)
