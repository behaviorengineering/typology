# Package evidence contract

Language-neutral artifacts written by Typology harvest and consumed by Majordomo
gates. Harvest is per language; file names and YAML fields stay stable.

## Files

| File | Role |
|---|---|
| `tmp/typology/package_roles.yaml` | Observed roles and labeled import edges |
| `tmp/typology/package_contracts.md` | Public-contract summary for LLMs |
| `tmp/typology/package_rlm_context.md` | Progressive AST context (bodies fenced per language) |
| `tmp/typology/package_symbols.json` | TypeScript symbol facts (inject, implements, member access). A JSX element such as `<Menu.Item>` counts once, not once per tag |

Majordomo copies these under `evidence/typology/`.

## `package_roles.yaml`

```yaml
packages:
  - path: internal/board          # required; repo-relative package path
    role: dto                     # entrypoint|server|dto|exec_runner|aggregator|adapter|config|observability|unknown
    confidence: 0.90
    evidence: [json_tags, ...]    # portable token strings; never folder names
    inspected_stage: 1
    language: go                  # go|python|typescript (optional for readers; writers always set)
    candidate_role: ...           # optional; the suspected role when role is unknown
edges:
  - from: internal/server
    to: internal/board
    kind: fills_dto               # importer fills a dto target
```

Edge kinds: `fills_dto`, `uses_runner`, `serves_server`, `composes`, `reads_config`, `imports`.

## Portable delivery tokens

Harvests map language-specific AST signals onto shared evidence tokens and
`PackageEvidence` flags. Tokens that appear in role `evidence` lists:

| Token | Meaning |
|---|---|
| `has_main` / `cli_main` | Entrypoint / `__main__` / console script. A Python `if __name__ == "__main__":` block does not count in a package another package imports, unless `pyproject.toml` declares a module of that package as a command |
| `json_tags` / `typed_fields` | Serialization or typed data shapes (Go tags; Pydantic/dataclass/TypedDict) |
| `delivery:http` / `http_surface` | HTTP app or handler surface |
| `delivery:grpc` | gRPC service surface |
| `imports_net_http` / `http_surface_ident` | HTTP client or server imports |
| `imports_os_exec` / `subprocess_exec` | Process execution |
| `imports_otel` / `imports_prometheus` | Observability boot |
| `go_embed` / `embeds_static` | Embedded static UI (Go) |
| `orchestration_export` | Aggregator/collect/build surface |
| `load_save_exports` | Config load/save surface |
| `exports_client_surface` | Thin external adapter |
| `starts_goroutine` / `uses_channel` / `takes_context` / `calls:<package>.<name>` | Signs of real work in a Go package that otherwise looks like `dto` |
| `binds_routes:<n>` / `starts_listeners:<n>` / `handles_requests:<n>` / `weak_serving_calls:<n>` | Traces of serving in a Go package that otherwise only looks like a server |
| `calls_out:<n>` / `mentions_http_client:<n>` / `uses_sdk:<n>` | Traces of reaching another system in a Go package that exports a client or a `New` function |
| `builds_commands:<n>` | Commands that a Go package builds with a command-line library, plus its `Run(args []string) int` methods |
| `reads_settings:<n>` | Places where a Go package takes settings from the environment, flags, a settings library or a decoded file |
| `telemetry_lines:<n>/<total>` | How many function and variable lines of a Go package that imports a telemetry library use it |
| `container_lines:<n>/<total>` | How many function lines of a Go package that keeps a framework container touch it |
| `method:<Type>.<name>` / `func:<name>` | Signs of real work in a Python package that otherwise looks like `dto` |

## Doubtful `dto` roles

A package that looks like `dto` but shows signs of real work is published as
`role: unknown`, `candidate_role: dto` and `confidence: 0.40`, with the signs
in `evidence`. In a Go package one sign is a doubt and two or more remove the
suspicion. In a Python package any sign is a doubt. In the assembly graph,
`needsReview` marks the doubtful packages with a cable that would be wrong-way
if they were `dto`: read their code to settle the role.

## Go `server` roles

HTTP names, embedded files and generated stubs also appear in shared code, so
they do not make a Go package a `server`. Its hand-written code must do one of
these:

- register a gRPC service or build a Connect handler;
- bind a route path or start a listener, with at least 20% of its function lines
  in functions that serve requests;
- handle requests in at least half of its function lines.

A call on a known router binds a route even when its path is not in sight. A
package whose every route is a metrics, profiling, health or version page is
support code, not a `server`. If it also starts a listener, it is doubtful.

Some code only looks as if it receives requests, and does not count: middleware,
meaning a function or a struct that is given a handler and hands requests on to
it; a file that starts an `httptest` server; and a function that offers another
package's `Register...` function under the same name.

A package with a weaker trace, such as a sign-in callback inside a client, one
handler, or a route call without a path or a known router in sight, is published
as `role: unknown` and `candidate_role: server`, and `needsReview` marks it in
the same way as a doubtful `dto`. A package with no trace gets the role its
other evidence supports.

## Go `adapter` roles

Shared code also imports `net/http` and exports `New` functions, so they do not
make a Go package an `adapter`. Its hand-written code must reach another system:
send an HTTP request, open a connection, run a query or build another package's
client. The functions that do so must hold at least 4% of its function lines,
and the package must not use a command-line library.

A package with a weaker trace, such as a mention of `http.Client`, use of an SDK
or too small a share, is published as `role: unknown` and
`candidate_role: adapter`, and `needsReview` marks it in the same way as a
doubtful `dto`. A package with no trace gets the role its other evidence
supports. Calls made through a library typology does not know leave no trace.

A package can also call out while it answers requests, as a login hook does. When
the functions that take a request and its response hold more lines than the
functions that call out, and at least a quarter of all function lines, the
package is doubtful in the same way, and `handles_requests` in its evidence says
why. Middleware does not count as answering a request.

## Go `cli` roles

Helpers and templates also import a command-line library or call a method named
`Execute`, so neither makes a Go package a `cli`. Its hand-written code must
build a command, and the functions that build one or are handed one must hold
at least 20% of its function lines. A package that other evidence gives a role
keeps that role, except `exec_runner`: a command that starts a program imports
`os/exec` and has a `Run` method too, so command code decides.

A package that builds a command in a smaller part of its code is published as
`role: unknown` and `candidate_role: cli`, and `needsReview` marks it in the
same way as a doubtful `dto`. A package that uses the library and builds no
command gets no `cli` label. A package without such a library is still a `cli`
when it exports a function that takes arguments and a stream and dispatches on
flags or subcommands.

In the assembly graph `cli` sits in layer 1 beside `server`, in every language,
so a command may start a server.

## Go `config` roles

Test cases, plugins and saved records are loaded too, so a function named `Load`
beside a type named `Options` does not make a Go package `config`. Its
hand-written code must also read settings: from the environment, flags, a
settings library, or a file whose text it decodes. The functions that read them,
or that take or return a settings type, must hold at least half of its function
lines. A settings type is a struct that has settings tags such as `yaml` or
`env`, that is used by a function reading settings, or that sits in a field of
another settings type.

A package that reads settings in the smaller part of its code is published as
`role: unknown` and `candidate_role: config`, and `needsReview` marks it in the
same way as a doubtful `dto`. A package that reads none gets the role its other
evidence supports. Python and TypeScript packages keep their own rules.

## Go `observability` roles

Most packages of an instrumented program import OpenTelemetry or the Prometheus
client to report on themselves, so the import does not make a Go package
`observability`. It must also do one of these:

- build or set the program's tracing, metrics or logging provider;
- return a type from a telemetry library in at least 20% of its exported
  functions and methods;
- use telemetry in at least half of its function and variable lines.

A line uses telemetry when it is in a statement that names the library or a
value that came from it. A statement that holds a function is judged by the
statements inside that function. The OpenTelemetry Collector does not count: in
a package built on it, trace data is the product.

A package that uses telemetry in 20% to 50% of its lines is published as
`role: unknown` and `candidate_role: observability`, and `needsReview` marks it
in the same way as a doubtful `dto`. A package with less gets the role its other
evidence supports. A logging package that rarely touches a telemetry library
leaves too little trace, so it is not labelled. Python and TypeScript packages
keep their own rules.

## Go `container` roles and lookups

A Go package is a `container` when it keeps a dig, fx or do container that it
creates, or exports a bag of services from three or more first-party packages.
Ordinary code can keep a framework container too. When a package's accessors
hand out its own type and never the framework container or a service by type,
and fewer than 20% of its function lines touch the container, it is published
as `role: unknown` and `candidate_role: container`. `needsReview` marks it when
another package looks services up in it.

In the assembly graph, importing a container is wrong-way only when the importer
looks its services up there (`containerCase: locator`). Not every call to a
container is a lookup:

- an `entrypoint` or `cli` package is start-up code, so its cable is `root`;
- code that only registers services in the framework container it gets, or is
  itself registered and takes nothing out, is `root`;
- an accessor that returns something else, such as a start time, does not count;
- a package that is handed a `*dig.Container` as an argument is a `parameter`;
  it is a lookup only when the package keeps the container in a field or
  variable and invokes it outside the code that registers services.

The second and third apply to packages that keep a framework container. An
accessor of a hand-written bag of services always counts.

## Contracts / RLM markdown

Heading and flag style stay stable (`hasMain`, delivery flags, role, confidence).
Body fences use `go`, `python`, or `typescript` from the package `language`.
Majordomo gates do not parse fences.

## Harvest languages

| Language | Root markers | Parser |
|---|---|---|
| Go | `go.mod` / `go.work` | Pure-Go gotreesitter v0.58.0, Go grammar, + `go list`; `go/parser` for files over 512 KiB and the few the grammar cannot read |
| Python | `pyproject.toml`, `setup.cfg`, `setup.py` | Pure-Go gotreesitter v0.58.0, Python grammar (no CPython). A file the grammar cannot read in full, such as one with a `lazy import` from Python 3.15, counts as a parse failure |
| TypeScript | `package.json`, `tsconfig.json` | Pure-Go [gotreesitter](https://github.com/odvcencio/gotreesitter) v0.58.0, TypeScript and TSX grammars. A file with a syntax error still gives the evidence the grammar could read |

Harvests feed the same role classifier and writers. Mixed repos merge packages
into one topology. A `package.json` without `.ts` / `.tsx` sources is ignored
so a Go repo with a frontend manifest still harvests as Go.
