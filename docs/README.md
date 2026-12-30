# Vramlot engineering decisions

Read the [engineering architecture](engineering-architecture.md) for the system as a whole and the [experimental evidence](evidence.md) for the limits of the observations.

The [verification specification](../specs/verification.md) applies these decisions to individual submissions. Use the [review exercises](../testdata/acceptance/cases.md) to compare a local result with an independent verdict.

| Record | Standing | Decision owner |
|---|---|---|
| [ADR-001 · Keep consumers independently verifiable](decisions/001-keep-consumers-independent.md) | Accepted for planning through the approved engineering intent | Vramlot owner |
| [ADR-002 · Verify against independent expectations](decisions/002-verify-against-independent-expectations.md) | Accepted for planning after the integrity study | Vramlot owner |
| [ADR-003 · Share engineering verification through a versioned executable](decisions/003-share-verification-through-an-executable.md) | Accepted for Engineering Foundation | Vramlot owner |
| [ADR-004 · Require deterministic artifact selection and independent recovery](decisions/004-select-artifacts-by-version-and-digest.md) | Accepted for Engineering Foundation | Vramlot owner |

**Accepted for planning** identifies the constraints used to define the milestone. **Accepted for Engineering Foundation** authorizes the design for that milestone. The owner accepted ADR-003 and ADR-004 on 30 December 2026. The first implementation can change format, platform or packaging while preserving those decisions. Product adoption and production release require separate decisions.

## How to maintain the record

Engineering decisions have their own sequence within `vramlot-engineering`. Product decisions belong to the product repository. Cite the repository with the number in cross-repository discussions.

Record one consequential choice per ADR. Link the evidence, alternatives, trade-offs and circumstances that would change the decision. The owner accepts or declines proposals. Record the date and scope of acceptance. Preserve accepted reasoning when it changes by adding a superseding ADR and linking both records. Update the index and architecture in the same change.

Keep executable behavior in the owning specification and tests. An ADR explains why a constraint exists. If code and specification diverge, reproduce the difference and determine whether it is a defect, documentation drift or a new decision. An issue alone cannot weaken an accepted requirement.
