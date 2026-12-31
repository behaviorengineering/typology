---
name: typology-cable-board
description: >-
  Manage the Typology cable board: generate and read the portable package
  wiring graph (CLI: typology assembly-graph / boards register), open the
  interactive viewer with typology boards serve (embedded SPA; no local npm),
  interpret hubs, leaves, roles, import cables, and wrong-way edges, and steer
  AI implementation so new imports stay intentional. Load when the operator
  says cable board, assembly graph, boards register, boards serve, package
  wiring, import cables, wrong-way imports, hubs/leaves, or asks to implement
  against observed wiring.
---

# Typology cable board

**Moral:** The cable board is the observed package wiring board. Packages are posts. Import edges are cables. Roles and layers say which way a cable may run. The catalog is intent; the cable board is what the code actually wires. Implement against both: match catalog ownership, then refuse new wrong-way cables unless the operator accepts the debt.

**CLI:** `typology assembly-graph` (machine JSON) · `typology boards register` (XDG + viewer; bare command opens a TTY wizard) · `typology boards serve` (embedded SPA over XDG boards) · **Default artefact:** `tmp/typology/assembly-graph.json` · **Library:** `pkg/assemblygraph/` · **Viewer:** [`pkg/viewer/cable-board/`](../../../pkg/viewer/cable-board/) · **Catalog skill:** [catalog/SKILL.md](../catalog/SKILL.md) · **CLI skill:** [cli/SKILL.md](../cli/SKILL.md) · **First map:** [journey/SKILL.md](../journey/SKILL.md)

Human and agent name: **cable board**. Machine harvest keeps the stable id `assembly-graph`. Viewer registration is `boards register` / `boards sync`; operators open with `boards serve`.

## When to load

- Operator says cable board, assembly board, assembly graph, package wiring, or asks to open the board viewer
- Before adding or changing package imports across module internals
- When diagnosing hubs, leaves, sole importers, or wrong-way layer edges
- During journey cluster-pass when the graph must explain merge candidates
- When implementing code that must respect observed roles (entrypoint, surface, aggregator, dto, config)

MUST NOT use this skill as a substitute for [catalog/SKILL.md](../catalog/SKILL.md) when editing slice YAML shape. MUST NOT use it as a substitute for [journey/SKILL.md](../journey/SKILL.md) when walking or freezing slices.

## Vocabulary

| Term | Meaning |
|------|---------|
| Cable board | The portable wiring document (JSON), the interactive viewer, and the practice of reading and implementing against them |
| Viewer | React board under `pkg/viewer/cable-board/` that loads `assembly-graph.json` (detangle on select, layers, wrong-way marks) |
| Post / node | One package (`path`, degrees, role, layer, hub/leaf flags) |
| Cable / edge | One directed import (`source` → `target`), optionally with `roleKind` |
| Wrong-way | A cable that climbs outward in role layer (inner imports outer) or a dto/config/observability package importing a surface/entrypoint/aggregator |
| Unclassified | A cable with the role `unknown` at either end (`unclassified: true`). Typology cannot judge its direction, so it never counts as wrong-way; classify the package to bring the cable into the count |
| Needs review | A package whose code does not settle its role (`needsReview: true`, role `unknown`), with a cable that would be wrong-way if the suspected role were right. `candidateRole` is the suspicion: `dto` for a data package with signs of real work, `server` for a Go package where request handling is a small part of the code, `adapter` for a Go package with only a trace of calling another system or that mostly answers requests, `cli` for a Go package where commands are a small part of the code, `config` for a Go package that reads settings in the smaller part of its code, `observability` for a Go package that uses a telemetry library in a smaller part of its code, `container` for a Go package that keeps a dependency-injection container but is mostly about something else. Read the code to settle it; the signs are in `evidence`. If you are not sure after reading, ask a person |
| Contract | A cable with a generated API package (protobuf, gRPC, OpenAPI or GraphQL output, role `contract`) at either end (`contract: true`). Any package may import a contract, and a generator wrote the contract's own imports, so it never counts as wrong-way. Change the schema, not the generated code |
| Container case | How a package uses a container it imports (`containerCase`). **Locator**: a package that is not a composition root reaches the container for its services (the container's global accessor, or methods on a container it keeps). It is wrong-way and blocks. **Root**: the entrypoint, or the one wiring helper it calls, builds the container and wires services into it. A Go package that only registers its own services in the container is a root too, and so is a Go command. It never counts. **Parameter**: the package receives the container, or the whole runtime, as an argument and reads fields from it. It never counts |
| Advisory | Set on a parameter cable that receives the whole runtime (`advisory: whole_runtime`). `advisoryFields` names the runtime fields and methods the package reads through it. It never blocks; it says which services to pass in instead |
| Precision | Where `advisoryFields` came from (`precision`). **typed**: the type checker resolved each field, including through embedded fields. **syntax**: names were matched in the syntax tree, which can miss a field or count one that belongs to a different value. Root and locator cables are always `syntax` |
| Test support | A package only test code uses (role `test_support`, layer 0), such as a harness that starts the servers it tests. It has test-framework imports in production files, and every first-party importer is itself test support. A composition root inside test support is expected: never raise it as a second root |
| Hub | High fan-in or fan-out package (board marks `isHub`) |
| Leaf | Package with no outbound imports inside the board (`isLeaf`) |
| Role | Observed package role from evidence (`entrypoint`, `http_surface`, `cli`, `aggregator`, `adapter`, `exec_runner`, `dto`, `contract`, `config`, `observability`, `test_support`, `unknown`) |
| Slice board | Cable board projected through one catalog slice: owned packages plus boundary stubs |
| Boundary stub | Lightweight node for a package outside the selected slice (`isBoundary`, `boundaryKind`, `ownerId`) |
| Missing binding | Boundary cable with no matching `sliceBindings` / allowed `componentBindings` (`bindingStatus: missing`) |
| Scope | On slice boards only: **Internal** (owned packages), **External dependents** (outside packages that import this slice), **Depends on others** (outside packages this slice imports). Second toolbar row under the wiring layers. |

## Commands

```text
typology assembly-graph REPO [--module PATH] [--catalog PATH] [--slice SLICE|--all-slices] [--out PATH|--out-dir DIR] [--precision typed|syntax]
```

Defaults: writes `REPO/tmp/typology/assembly-graph.json`. In a multi-module workspace, harvest uses catalog `scope.modules` when present (same as discover/validate); `--module PATH` still overrides to one module. With `--slice`, the board keeps only that slice's owned packages plus boundary stubs. With `--all-slices`, each catalog slice is written under `--out-dir` (default `tmp/typology/boards/<slice>/assembly-graph.json`). Library equivalent: `assemblygraph.Build`, optional `assemblygraph.Project`, then `assemblygraph.WriteJSON`.

Both `assembly-graph` and `boards register` type-check Go packages by default, so Go advisory fields carry `precision: typed`. A package that does not type-check, or has files only another platform builds, keeps the syntax result, and the command prints how many did. `--precision syntax` skips the type check on very large repositories.

Companion topology view (text, not the cable-board JSON): `typology show graph REPO` (see [cli/SKILL.md](../cli/SKILL.md)).

Interactive viewer (human surface for the same JSON):

```text
# After boards register (any consumer repo; no local npm):
typology boards serve [--addr HOST:PORT] [--viewer PUBLIC_DIR]

# React source HMR (Typology checkout; same XDG boards.json):
make cable-board-dev
# or: typology boards serve --dev [--viewer-src DIR]

# Production embed refresh only (releases / go install):
make cable-board-dist
```

One server serves many named boards. Register a board without touching the
others (stable id: lowercase, digits, hyphens):

```text
# Interactive (from inside a consumer repo, TTY):
typology boards register

# Non-interactive / CI:
typology boards register REPO BOARD_ID [--module PATH] [--label TEXT] [--make-default] [--prefix PREFIX] [--viewer PUBLIC_DIR] [--precision typed|syntax]
typology boards register REPO BOARD_ID --slice SLICE [--catalog PATH] [--module PATH] [--label TEXT] [--prefix PREFIX] [--viewer PUBLIC_DIR] [--precision typed|syntax]
typology boards register REPO --all-slices [--prefix PREFIX] [--catalog PATH] [--module PATH] [--viewer PUBLIC_DIR] [--precision typed|syntax]
typology boards sync [--viewer PUBLIC_DIR]
typology boards serve [--addr HOST:PORT] [--viewer PUBLIC_DIR]
typology boards path [--yaml|--config|--data]
```

Then open `http://localhost:5173/?board=BOARD_ID` in one window and another
board id in a second window. Durable registry: `~/.config/typology/boards.yaml`.
Share graphs: `~/.local/share/typology/boards/<id>/`. The viewer reads a
materialized `public/boards.json` projection. Only the tiny-module sample is
committed; consumer boards stay under XDG. Optional URL override:
`http://localhost:5173/?src=/assembly-graph.json`.

Prefer slice boards for human review when a full-module board is dense. When
several repos share one viewer, MUST pass `--prefix` so board ids become
`<prefix>-<slice>` (for example `?board=product-a-chronology`). Boundary stubs
are dashed cards; amber dashed cables mean missing catalog bindings.

Machine-only harvest (no XDG registry):

```text
typology assembly-graph REPO --out PATH
```

`$MOD` is `go list -m -f '{{.Dir}}' github.com/behaviorengineering/typology` when Typology is only a dependency.

## Steps

1. **Scope:** resolve the repository root and optional `--module` the same way as [cli/SKILL.md](../cli/SKILL.md). MUST NOT scan every `go.work` module by accident.
2. **Generate:** prefer `typology boards register REPO BOARD_ID --slice SLICE --viewer PUBLIC_DIR` (or `--all-slices`) when a human needs the viewer. Humans MAY run bare `typology boards register` for the interactive wizard. For machine-only checks, `typology assembly-graph REPO --catalog PATH --slice SLICE` is enough. Confirm stdout reports owned nodes, boundary stubs, and missing bindings for slice boards.
3. **Open the viewer (when a human needs the board):** register with `typology boards register REPO BOARD_ID` (use the slice id as BOARD_ID for single-repo slice boards; pass `--prefix` when multiple repos share the viewer; pass `--viewer` to materialize). Prefer `typology boards serve` (embedded SPA; no local npm). Optional: `npm run dev` from `pkg/viewer/cable-board` when iterating on the React app itself. Agents MAY skip the viewer when only machine checks are required, but MUST still regenerate and read the JSON.
4. **Read the board:** open `http://localhost:5173/?board=BOARD_ID` (or `?board=<prefix>-<slice>&repo=<prefix>`). Inventory hubs, leaves, boundary stubs, every edge with `wrongWay: true` (locator cables among them), every edge with `bindingStatus: "missing"`, and every edge with an `advisory`. On the viewer an advisory is an amber `advisory` pill on the package; hover it for the fields and their precision.
5. **Align with catalog:** map boundary debt back to `sliceBindings` / `componentBindings` / `owns` per [catalog/SKILL.md](../catalog/SKILL.md). Refine the catalog, regenerate, re-open the board.
6. **Implement:** when adding imports, prefer cables that stay inward on role layer and that match declared bindings. Follow the container-case rules below for any cable into a container. After the change, regenerate the board and re-check wrong-way, missing-binding and advisory counts.
7. **Debt:** if a wrong-way or missing-binding cable must remain, record it in `.typology/typology-journey.md` under technical debt (or the consumer's agreed debt log) with target refactoring. MUST NOT silently accept new boundary debt.

## Core constraints

**CONSTRAINT:** Agents MUST call the artefact a cable board in operator-facing prose. Stable harvest CLI ids are `assembly-graph` (machine JSON) and `boards register` (XDG + viewer; interactive wizard on bare register).

- MUST: say "cable board" when tutoring or summarizing wiring
- MUST: run `typology assembly-graph` or `typology boards register` (not an invented `cable-board` command)
- MUST NOT: invent a second JSON format or a parallel command name in scripts

Enforcement: skill load; CLI help lists `assembly-graph` and `boards`
Violation: STOP, correct the command to `typology assembly-graph` or `typology boards register`, keep human wording as cable board

CORRECT:
```text
Regenerate the cable board: typology boards register . chronology --module engine --slice chronology --viewer pkg/viewer/cable-board/public
```

PROHIBITED:
```text
typology cable-board .
```

**CONSTRAINT:** When a confirmed catalog exists, human-facing boards SHOULD be slice-scoped. Every human-facing board MUST have a stable id (prefer the catalog slice id within one repo).

- MUST: use `--slice` / `--all-slices` on `boards register` (or `assembly-graph`) for review boards when slices are confirmed
- MUST: keep boundary stubs for external callers and dependencies; MUST NOT drop cross-slice cables from the projection
- MUST NOT: treat the full-module board as the default human view when slice boards are available

Enforcement: skill steps + viewer README
Violation: STOP, project with `--slice`, register `?board=<slice-id>`

**CONSTRAINT:** When registering boards from more than one consumer repository into the same viewer, agents MUST pass `--prefix` so board ids, graph paths, and localStorage keys stay unique.

- MUST: use `typology boards register … --prefix <repo>` (or `<prefix>-<slice>` as BOARD_ID) for multi-repo refresh
- MUST: treat `~/.config/typology/boards.yaml` as the durable registry and `~/.local/share/typology/boards/` as graph storage (respect `TYPOLOGY_CONFIG_DIR` / `TYPOLOGY_DATA_DIR`)
- MUST: treat the wizard's default viewer public dir as `~/.local/share/typology/viewer/public/` (same data-dir root); pass an explicit `--viewer` checkout path only when materializing into the module Vite tree
- MUST: let `boards register` / `assembly-graph` read catalog `scope.modules` for multi-module workspaces (same as discover); pass `--module` only to override to one module
- MUST: materialize into the viewer with `--viewer` on register or `typology boards sync --viewer`; MUST NOT treat `public/boards.json` as the source of truth
- MUST: treat the full board id as the storage scope; MUST NOT migrate bare-id layout into a prefixed id silently
- MUST NOT: register bare slice ids from two repos into one registry

Enforcement: CLI `--prefix` + XDG YAML + `boards[].repo`; viewer groups by repo
Violation: STOP, re-register with `--prefix`, use `?board=<prefix>-<slice>`

CORRECT:
```text
typology boards register /path/to/product-a --all-slices --prefix product-a --module engine --viewer pkg/viewer/cable-board/public
# durable: ~/.config/typology/boards.yaml
# open http://localhost:5173/?board=product-a-chronology
```

PROHIBITED:
```text
# Two repos both register ?board=chronology into the same viewer without --prefix
typology boards register /a --all-slices --viewer pkg/viewer/cable-board/public
typology boards register /b --all-slices --viewer pkg/viewer/cable-board/public
```

**CONSTRAINT:** When the operator asks to *see* or *open* the cable board, agents MUST use `typology boards serve` (embedded SPA) after register/sync. MUST NOT invent a second graph format or point humans only at raw JSON when a visual walk is requested. Local `npm run dev` is only for editing the React sources under `pkg/viewer/cable-board/`.

- MUST: regenerate with `typology boards register REPO BOARD_ID` (stable id per repo scope; pass `--viewer` to materialize), or point the human at bare `typology boards register` for the wizard
- MUST: give the human a `?board=BOARD_ID` URL; open a second window with a different board id when comparison is requested
- MUST: run `typology boards serve` when a human needs the interactive board (no local npm required for operators)
- MUST NOT: claim the viewer is unavailable while a released typology binary embeds the SPA (or this checkout has run `make cable-board-dist`)

Enforcement: viewer README + skill steps; board id present in `~/.config/typology/boards.yaml`; `boards serve` loads the board
Violation: STOP, register/sync, then `typology boards serve`

CORRECT:
```text
typology boards register . chronology --module engine --slice chronology
typology boards serve
# open http://127.0.0.1:5173/?board=chronology
```

PROHIBITED:
```text
Here is the JSON path only; there is no UI for cable boards.
```

**CONSTRAINT:** Before claiming an implementation that adds internal imports is done, MUST regenerate the cable board and inspect wrong-way edges that touch the changed packages.

- MUST: run `typology assembly-graph` after meaningful import edits
- MUST: list new or remaining wrong-way cables that involve edited packages
- MUST NOT: claim clean wiring while those edges stay unexplained

Enforcement: compare wrong-way count and edge ids before vs after; read `wrongWayReason`
Violation: STOP, fix the import direction or record debt with operator approval

CORRECT: after adding `internal/billing/store` → `internal/ledger`, regenerate board; confirm no new wrong-way on those ids

PROHIBITED: merge a PR that adds `internal/board` → `internal/server` without regenerating or explaining the wrong-way mark

**CONSTRAINT:** Cable board is observation. Catalog is intent. MUST NOT treat the JSON as permission to ignore slice ownership or bindings.

- MUST: update catalog ownership or bindings when the intended architecture changes
- MUST: load [catalog/SKILL.md](../catalog/SKILL.md) before editing YAML
- MUST NOT: "fix" a wrong-way finding by rewriting the JSON by hand

Enforcement: catalog validate + regenerated board; JSON is always regenerated output
Violation: STOP, discard hand-edited JSON, fix code or catalog, regenerate

CORRECT: move a package under the owning slice in YAML, then implement the import the binding allows

PROHIBITED: delete a `wrongWay` flag in `assembly-graph.json` to clear a finding

**CONSTRAINT:** Wrong-way cables are fail-loud signals for agents, not optional style nits.

- MUST: treat `wrongWay: true` as a blocking finding for any cable introduced in the current change set unless the operator explicitly accepts debt
- MUST: prefer fixing import direction (outer depends on inner) over layering exceptions
- MUST NOT: add dto/config/observability → entrypoint/http_surface/aggregator imports

Enforcement: board `wrongWay` / `wrongWayReason`; role layers in `assemblygraph`
Violation: STOP, reverse the dependency or extract a shared inner package; regenerate

CORRECT: HTTP surface imports aggregator; aggregator fills dto

PROHIBITED: dto package imports HTTP surface to "reuse a handler type"

**CONSTRAINT:** Multi-module boards MUST pass `--module` (or rely on catalog `scope.modules` via the same CLI conventions as discover) so the board matches the catalog scope under change.

- MUST: pass `--module PATH` when the workspace has multiple Go modules and the catalog scopes one of them
- MUST NOT: generate an unbounded board and use it to justify edits outside the active scope

Enforcement: CLI `--module`; catalog `scope.modules`
Violation: STOP, regenerate with the correct module path

CORRECT: `typology assembly-graph . --module engine`

PROHIBITED: board the whole monorepo, then refactor an out-of-scope UI module from engine findings

**CONSTRAINT:** A new locator cable MUST be treated as a blocking finding, like any wrong-way cable, and fixed by passing the services in.

- MUST: read which runtime fields the package uses, and pass those services in from the composition root, as parameters or constructor fields
- MUST NOT: fix a locator by passing the whole container or runtime instead. That only moves the finding from wrong-way to advisory
- MUST: keep an existing locator only as debt the operator accepts, recorded the same way as wrong-way debt (step 7)

Enforcement: edges with `containerCase: "locator"` and `wrongWay: true` on the changed packages, before and after
Violation: STOP, replace the container lookup with injected services, regenerate

CORRECT: `reports` called `yard.Default().Ledger`; the entrypoint now passes the ledger into `reports.New(ledger)`, and the locator cable is gone

PROHIBITED: `reports.New(yard.Default())`, which turns the locator into a whole-runtime parameter

**CONSTRAINT:** Root cables MUST NOT block or count, but each root MUST be in its place.

- MUST: check that each package with a root cable is an entrypoint (layer 0), a command, the one wiring helper the entrypoint calls, or a Go package that only registers its own services
- MUST: raise a deeper package that builds its own container with the operator as a second root. A root inside a `test_support` package, such as a harness that builds a test cluster, is expected and is not raised
- MUST: wire new services in the existing root, not in a new container elsewhere

Enforcement: edges with `containerCase: "root"`; the source node's `layer` and `role`
Violation: STOP, move the wiring into the existing root, or ask the operator about the second root

CORRECT: a new `notifier` service is registered in the same wiring helper `cmd/kennel` already calls

PROHIBITED: `billing` builds its own container to wire a `notifier` it needs

**CONSTRAINT:** Parameter advisories MUST NOT block, and MUST be narrowed only in code the change already edits.

- MUST: pass only the named services into new code, never the whole runtime. Explain any new advisory in the report to the operator
- MUST: narrow an existing advisory only when the change already edits that package. Mention untouched advisories in the report and leave them as they are
- MUST: read the code to confirm the field list before narrowing an advisory with `precision: "syntax"`

Enforcement: edges with `advisory` on the changed packages, before and after; their `advisoryFields` and `precision`
Violation: STOP, pass the named services in new code, or revert the unrequested narrowing

CORRECT: the change edits `trainer`, whose cable lists `Bell, Feed (typed)`; `trainer.Call` now takes those two services

PROHIBITED: narrowing advisories in five untouched packages during an unrelated fix

## Board JSON (contract)

Top level: `nodes`, `edges`, optional `slice` (set on projected boards), optional `unread` (counts of files the parser rejected and imports that got no cable; absent when the harvest read everything).

Node fields agents MUST read: `id`, `path`, `inDegree`, `outDegree`, `imports`, `importedBy`, `isHub`, `isLeaf`, `layer`, optional `role`, `roleConfidence`, and on stubs `isBoundary`, `boundaryKind`, `ownerId`.

Edge fields agents MUST read: `id`, `source`, `target`, optional `roleKind`, `wrongWay`, `wrongWayReason`, `unclassified`, `contract`, and on boundary cables `bindingStatus`, `boundaryKind`. On cables into a container: `containerCase` (`locator`, `root` or `parameter`) and `precision` (`syntax` or `typed`); on parameter cables that receive the whole runtime, `advisory` (`whole_runtime`) and `advisoryFields`.

Contract smoke: `scripts/check-assembly-graph.py` in this module.

## Pre-completion checklist

- [ ] **Generated:** `typology assembly-graph` wrote JSON for the scoped repo/module
      Method: file exists; CLI stdout shows node/edge counts
      Pass: non-empty `nodes` and `edges`
      Fail: STOP, fix harvest/CLI errors, regenerate
- [ ] **Viewer when requested:** if the operator asked to see the board, `typology boards serve` is running on current JSON
      Method: board id in `~/.config/typology/boards.yaml`; materialized `boards.json`; `http://127.0.0.1:5173/?board=ID` loads
      Pass: human can open the named board, or operator waived the UI this turn
      Fail: STOP, register/sync, then `typology boards serve`
- [ ] **Wrong-way reviewed:** every `wrongWay` edge that touches this change is fixed or logged as debt
      Method: filter edges with `wrongWay: true`
      Pass: none new unexplained, or debt rows exist
      Fail: STOP, fix imports or record debt with operator approval
- [ ] **Container cables reviewed:** no new locator; roots in place; new advisories explained
      Method: filter edges by `containerCase` and `advisory` on the changed packages
      Pass: no new locator, no new root outside the entrypoint, its wiring helper or test support, and each new advisory named in the report
      Fail: STOP, pass the services in, move the wiring to the root, or explain the advisory
- [ ] **Catalog aligned:** cross-slice cables have sliceBindings (and componentBindings when required)
      Method: [catalog/SKILL.md](../catalog/SKILL.md) + `typology validate` when a catalog exists
      Pass: validate clean or debt logged
      Fail: STOP, add bindings or revert the cable
- [ ] **No hand-edited board:** JSON was regenerated, not patched
      Method: only CLI/library write path used
      Pass: no manual JSON surgery
      Fail: STOP, regenerate from source
