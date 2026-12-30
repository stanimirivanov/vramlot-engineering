# Inspect a consumer plan

Use `vramlot-eng plan` to see which checks a consumer declares, in order. A successful plan means the declaration is valid. It establishes nothing about installed tools, test outcomes or [verification completeness](verification.md#decide-whether-evidence-is-complete).

## Try it

From the engineering repository root on Linux AMD64, use Go 1.24 or later to install a development build into a temporary directory. The first build may download the TOML dependency. The example initializes a separate Git checkout to keep discovery inside the sample consumer.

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
| `dev` | 1 | 1 | `plan` |
| `dev` | No manifest required | 1 | `--help`, `--version` |

These versions evolve independently. This build rejects other manifest versions, including experimental schema 2. A local `dev` build has no release pin. See the [compatibility rules](../docs/engineering-architecture.md#compatibility-and-trust) before changing any version.

## Select a root

Use `--root DIR` to select the exact directory containing `engineering.toml`. Relative paths start at the caller’s working directory. The resolved root must be a valid UTF-8 path so both output formats identify the same directory.

Without `--root`, search the working directory and its parents through the first directory containing a `.git` file or directory, or the filesystem root. Exactly one manifest must be present in that search. Use an explicit root to resolve ambiguity. The CLI never merges declarations.

## Declare checks

The manifest requires integer `schema = 1` and at least one entry in the `checks` array of tables. Keys are case-sensitive. Each entry has exactly two fields.

- `id` is a unique, case-sensitive, nonempty string without control characters or surrounding whitespace.
- `command` is an array of literal strings. The first is a nonblank executable name or path without control characters. Further arguments may be empty. NUL is invalid anywhere. Keep native build settings and assertions in the consumer.

Root paths, check IDs and executable names appear in output. Keep secrets out of the declaration. Inspection reports argument counts and omits argument values.

## Read the result

Choose `--format human` (default) or `--format json`. Options can precede or follow the command and accept a separate value or `--name=value`. Specify each option at most once. Only `plan` accepts `--root`.

Human diagnostics go to stderr. A JSON request emits one object on stdout even for invalid input. It includes `schemaVersion`, `engineeringVersion`, `exitCode` and the command when recognized. Help, version and errors use `message`. A successful plan adds `root`, `manifestSchema` and an ordered `plan` array of `id`, `executable` and `argumentCount`.

Exit 0 means the request succeeded. Exit 2 indicates an invalid request, root or declaration. The CLI rejects the whole plan, including on an empty inventory (V06), duplicate ID (V07) or unknown field (V08). It names the offending ID or field. A result write failure returns 4.
