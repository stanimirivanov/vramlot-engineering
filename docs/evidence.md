# Evidence for the engineering architecture

Two local studies on Linux AMD64 informed the proposal. The first compared alternatives. The second investigated whether a full verification result could be trusted for two small consumers. Both used a Go provider and a plain Node.js client. These were test fixtures. The product technology stack remains open.

## Ownership and maintenance

**H1 and H2 · A01–A08, T20–T24.** A UI accessibility requirement changed a test and its local registration on both sides. A timeout correction changed six files in two native consumers and two Go files in the shared design. The native platform started without a structured timeout model, which makes the comparison asymmetric. With the shared executable, the consumers could select the corrected rule separately. Platform and UI exit pairs moved from 1/1 to 3/1 to 3/3 to 1/3 as each selected or reversed the correction.

A third consumer copied a 49-line native runner plus four lines of configuration. The shared design needed a ten-line manifest. The test was small. The result supports a common place for shared rules, with limited evidence about long-term cost.

**H6 · Agent maintenance.** Ten fresh attempts across five pairs met 64 of 64 checks when ordinary Linux utilities were available. The narrower path met 63 of 64. One attempt per side, incomplete cost measurements and uneven starting capabilities leave agent productivity inconclusive.

## Verification integrity

**A04, A05 and V11.** Both first designs could pass with missing tests. One runner counted an empty file as a passing test. A local plan also passed after losing its integration requirement. The integrity follow-up required named tests and compared full reports against expectations held separately from the changed checkout.

The first follow-up tag passed its 66 probes. Independent review then found three errors.

| Counterexample | Required regression |
|---|---|
| A child package ran a test with the same name as a missing root test. | A package-qualified requirement remains unsatisfied and the result is incomplete even when the runner exits 0. |
| An ignored Go initializer changed a failure to a pass without changing source identity. | The identity changes when an effective input changes, regardless of Git ignore rules. |
| Invoking Go by absolute path omitted its version. | Record the actual executable and version for both command forms. |

The second tag, `v0.2.0-study.2` at `6e6f3af`, passed 70 integrity probes and 16 additional controls. An external evaluator accepted two complete reports and rejected 21 altered reports. A clean rebuild from a detached checkout reproduced the pinned executable. A reviewer independently reproduced success and a single failing assertion in each consumer.

The Go implementation grew from 467 to 724 non-test lines between the corrected starting point and the second tag. Manifest size grew from 32 to 38 lines across the two consumers. The study covered flat TAP and Go JSON suites, small standalone clones and a local artifact store. File hashing before and after execution can detect lasting changes. It cannot prove nothing changed transiently. A test name alone says little about assertion quality.

## Generated files

The [working-file policy](../specs/inputs.md#supported-checkout) was measured with the installed development CLI on Linux AMD64 with Go 1.27.3 and Git 2.53.0. The baseline was a standalone checkout containing a committed manifest running `/bin/true` and a `.gitignore` entry for `generated/`. The second run added 10,000 ignored 4 KiB files in that directory. The working tree stayed clean according to Git. A separate walk reproduced the reported digests and both file counts.

| Regular files | First run | Median of next nine | Warm range |
|---:|---:|---:|---:|
| 2 | 19 ms | 19 ms | 17–19 ms |
| 10,002 | 244 ms | 224 ms | 219–252 ms |

Each observation timed a new `vramlot-eng verify --format=json` process through exit, including Git, executable identification and both file walks. The first run followed fixture creation without flushing filesystem caches. Adding about 39 MiB across many files increased the warm median by 205 ms in the final sample. Earlier development runs ranged from 22 to 27 ms for the baseline and 298 to 349 ms for the larger tree. This single-machine result cannot predict a cold checkout, network storage or a different tree shape. It sets no performance threshold. Excluding a generated directory would save reads but could hide generated code. Keep disposable outputs outside the root and measure larger consumers before narrowing coverage.

## Supply and integration

| Comparison | Observation | Planning consequence |
|---|---|---|
| H3 · Direct selection and mise 2026.12.21 | B01–B14 passed separately with local files. With 0.1.0 absent and 0.1.1 on PATH, the tested mise configuration warned and ran 0.1.1 successfully. Direct selection returned 3. | Preserve that combined fault. Prefer direct verified selection in the first implementation. Real release origin and network outages remain untested. |
| H4 · Native service and Dagger 1.0.0 | A warm integration run took a median 143 ms natively and 897 ms through Dagger over five paired samples. After cancellation the provider was alive at six seconds and gone by twelve. Readiness consumed the abort intended for the client. | Use native loopback for the first demonstration. Exact Dagger I04 remains unrun. Revisit when several dependent services or build isolation justify the extra lifecycle work. |
| H5 · Native build and GoReleaser 2.20.7 | The archive digests differed. The unpacked executables had the same SHA-256 digest (prefix `7546c6f4ec67`) and behaved alike. The unguarded local snapshot produced a 0.0.0 archive without a tag. An explicit tag check stopped it. | Verify the archive and executable separately. Start with one native Linux target and a tag check. Reconsider release automation when target or metadata requirements grow. Published releases were outside both trials. |

These observations support the [engineering decisions](README.md). Hosted CI, trusted distribution, larger source trees and additional test formats need their own demonstrations. The trials establish no production delivery gate or performance budget.
