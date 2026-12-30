# Inspect a consumer plan

Use `vramlot-eng plan` to see which checks a consumer declares, in order. A successful plan means the declaration is valid. It establishes nothing about installed tools, test outcomes or [verification completeness](verification.md#decide-whether-evidence-is-complete).

## Try it

From the engineering repository root on Linux AMD64, use Go 1.24 or later to install a development build into a temporary directory. The first build may download module dependencies. The example initializes a separate Git checkout to keep discovery inside the sample consumer.

```sh
demo=$(mktemp -d)
GOBIN="$demo/bin" go install ./cmd/vramlot-eng
cli="$demo/bin/vramlot-eng"
"$cli" --help
"$cli" --version
git init -q "$demo/consumer"
mkdir -p "$demo/consumer/src"
cat > "$demo/consumer/engineering.toml" <<'TOML'
schema = 1

[[checks]]
id = "unit"
command = ["go", "test", "./..."]
TOML
"$cli" plan --root "$demo/consumer"
(cd "$demo/consumer/src" && "$cli" plan --format json)
```

Both plans should name the same consumer directory and one check, `unit`, with executable `go` and two arguments. The consumer needs no Go module. Planning never looks up, installs or runs its declared commands.

## Supported versions

| Executable version | Manifest `schema` | JSON result `schemaVersion` | Available operations |
|---|---|---|---|
| `dev` or [`tag+commit`](release.md) | 1 | 1 | `plan`, [`doctor` and `bootstrap`](provider.md), [`check ID` and `verify`](execution.md), [`observe` and `accept`](acceptance.md) |
| `dev` or [`tag+commit`](release.md) | No manifest required | 1 | `--help`, `--version` |

These versions evolve independently. This build rejects other manifest versions, including experimental schema 2. A local `dev` build has no release pin. See the [compatibility rules](../docs/engineering-architecture.md#compatibility-and-trust) before changing any version.

## Select a root

Use `--root DIR` to select the exact directory containing `engineering.toml`. Relative paths start at the caller’s working directory. The resolved root must be a valid UTF-8 path so both output formats identify the same directory.

Without `--root`, search the working directory and its parents through the first directory containing a `.git` regular file or directory, or the filesystem root. A symbolic link must resolve to one of those types. A broken link, named pipe or other invalid `.git` entry stops discovery with exit 2. Exactly one manifest must be present in the search. Use an explicit root to resolve ambiguity or bypass discovery. The CLI never merges declarations.

## Declare checks

The manifest requires integer `schema = 1` and at least one entry in the `checks` array of tables. Keys are case-sensitive. Each entry requires two fields.

- `id` is a unique, case-sensitive, nonempty string without control characters or surrounding whitespace.
- `command` is an array of literal strings. The first is a nonblank executable name or path without control characters. Further arguments may be empty. NUL is invalid anywhere. Keep native build settings and assertions in the consumer.

Two optional fields control [local execution](execution.md#select-checks). Earlier development builds reject both keys, so update the CLI before adding either field.

- `timeoutMs` is an integer from 1 to 60000 milliseconds. The default is 60000.
- `after` names the immediately preceding check by exact ID. That check must pass in the same run for this check to start. This rule cannot reorder the plan or link non-adjacent checks.

For [named test evidence](tests.md), specify `testSource` and a nonempty `requiredTests` array together. Inspection validates the command shape and lists the public source and names without running the reporter.

Use the optional [provider selection](provider.md#declare-a-dependency) and `requiresProvider` boolean for checks that need an identified local provider. Upgrade the CLI before adopting these keys. Earlier builds reject them. Both `doctor` and `bootstrap` accept `--root` and `--format`. Only `bootstrap` accepts `--from FILE`.

Human plans quote the root path, check IDs and executable names separately so spaces and line breaks stay unambiguous. Inspection reports argument counts and omits argument values. Keep secrets out of the declaration.

## Read the result

Choose `--format human` (default) or `--format json`. Options can precede or follow the command and accept a separate value or `--name=value`. Specify each option at most once. The `plan`, `check ID` and `verify` commands accept `--root`.

Human diagnostics go to stderr. A JSON request emits one object on stdout even for invalid input. It includes `schemaVersion`, `engineeringVersion`, `exitCode` and the command when recognized. Help, version and errors use `message`. A successful plan adds `root`, `manifestSchema` and an ordered `plan` array of `id`, `executable`, `argumentCount`, effective `timeoutMs` and any declared `after`.

Exit 0 means the request succeeded. Exit 2 indicates an invalid request, root or declaration. The CLI rejects the whole plan, including on an empty inventory (V06), duplicate ID (V07) or unknown field (V08). It names the offending ID or field. Type errors within a check identify its position in declaration order, starting at 1. TOML syntax errors report the file and line. A result write failure returns 4.
