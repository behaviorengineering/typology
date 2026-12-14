---
name: typology-cli
description: >-
  Run the Typology CLI: discover a Go repo into a draft catalog under
  tmp/typology/typology.yaml, emit doc skeletons, validate paths and imports,
  assembly-graph and boards register/sync, show a slice, remediate one slice.
  Load when the user asks to discover, emit, validate, show, remediate, or
  register cable boards, or when ValidateStructure is not enough and repo files
  must be checked.
---

# Typology CLI

**Moral:** Discover drafts. A human confirms slice names. One repository owns one catalog and its architecture docs. In a multi-module workspace, `scope.modules` is authoritative and `go.work` does not widen the scan. Emit writes docs only where the `<!-- typology:generated -->` marker is present. Validate fail-closes. Remediate scopes the agent to one slice.

**Binary:** `make build` → `./bin/typology`, or `go install github.com/behaviorengineering/typology/cmd/typology@latest` · **Catalog skill:** [catalog/SKILL.md](../catalog/SKILL.md) (load first when the YAML shape is in doubt) · **Cable board:** [cable-board/SKILL.md](../cable-board/SKILL.md) · **First map:** [journey/SKILL.md](../journey/SKILL.md) · **DocPages:** [docs/SKILL.md](../docs/SKILL.md)

## When to load

- First catalog on a Go module (load [journey/SKILL.md](../journey/SKILL.md) first; this skill is the command layer)
- Refreshing DocPage skeletons under `docs/develop` or the human architecture brief
- `typology validate` failures (missing path, import, or doc page)
- Scoping a fix to one slice (`remediate`)
- Registering or syncing cable boards (`boards register` / `boards sync`)

## Commands

```text
typology init REPO [--module PATH] [--version VERSION]
typology discover REPO [--module PATH] [--out PATH] [--docs-root PATH] [--suggest-merges]
typology emit REPO [--catalog PATH] [--docs-only] [--go-only]
typology architecture REPO [--module PATH] [--catalog PATH] [--out PATH]
typology assembly-graph REPO [--module PATH] [--catalog PATH] [--slice SLICE|--all-slices] [--out PATH|--out-dir DIR] [--precision typed|syntax]
typology symbols REPO [--out PATH]
typology boards register REPO BOARD_ID [--prefix PREFIX] [--slice ID] [--viewer PUBLIC_DIR] [--precision typed|syntax] [...]
typology boards register REPO --all-slices [--prefix PREFIX] [--viewer PUBLIC_DIR] [--precision typed|syntax] [...]
typology boards register   # interactive wizard (TTY)
typology boards sync --viewer PUBLIC_DIR
typology boards path [--yaml|--config|--data]
typology validate REPO [--module PATH] [--catalog PATH] [SLICE]
typology show [SLICE|graph] [--module PATH] [--json] [--catalog PATH]
typology remediate REPO SLICE [--module PATH] [--catalog PATH]
typology version
```

Default catalog: `REPO/.typology/typology.yaml`. `discover` writes its draft to `REPO/tmp/typology/typology.yaml` unless `--out` overrides it. `show` with no `--catalog` looks for `.typology/typology.yaml` or `typology.yaml` via `catalog.FindCatalog`. `show graph` displays the package import topology (in/out degrees, hubs, leaves, sole-importer merge candidates, stem collision warnings).

## Steps

1. **Bootstrap (Consumer)**: before the first Typology command in a consuming Go module, run `go run github.com/behaviorengineering/typology/cmd/typology@latest init REPO` (or pin a concrete `vX.Y.Z`). This adds the CLI to the selected module's `tool` directives and verifies `go tool typology version`. Pass `--module PATH` for a multi-module workspace; MUST NOT guess which module to change.
2. **Discover (Inventory)**: on a first map, follow [journey/SKILL.md](../journey/SKILL.md) (`typology discover REPO --suggest-merges`, which writes the draft to `REPO/tmp/typology/typology.yaml`). For a multi-module workspace with no confirmed catalog scope, pass `--module PATH`; MUST NOT scan every `go.work` module by accident. Raw discover writes a package-level draft and places shared platform leaves under `libraries[]` when the graph heuristic matches; MUST NOT treat 1:1 package clusters as final slice names, and MUST NOT invent a `platform` slice for those utilities.
3. **Cluster Pass (Domain Consolidation)**: run `typology show graph REPO` to inspect coupling metrics, hubs, and merge suggestions. Consolidate companion packages, job families, and sequential pipeline stages into true bounded contexts. Get operator approval on candidate clusters before slice-walk.
4. **Confirm (Slice Walk)**: operator accepts or renames consolidated slices and bindings (one slice per turn). MUST NOT emit or validate-as-done on unconfirmed names when this is a first map.
5. **Emit**: `typology emit REPO` writes catalog YAML (unless `--docs-only`), `.typology/README.md` (agent guidance), `.typology/tools.yaml` from CLI `opRuns`, ensures `AGENTS.md` points at `.typology/README.md`, a slice README hub, DocPage skeletons (unless `--go-only`), and program leaves. MUST NOT overwrite a doc page that exists and lacks `<!-- typology:generated -->`. On a first map, load [docs/SKILL.md](../docs/SKILL.md) after emit (journey phase `docs`). Default `docs.pages` follows surfaces and opRuns; MUST NOT treat six missing files per slice as architecture failure.
6. **Architecture brief**: `typology architecture REPO` writes `docs/architecture/typology.md`, combining catalog intent with observed Go topology and validation findings within `scope.modules`. Read it as a human diagnostic projection, not as a second source of truth. Have an agent or architect fix each finding or record the boundary debt in the journey file. The command preserves a report after its generated marker is removed.
7. **Cable board**: for package wiring (import cables, roles, wrong-way edges), load [cable-board/SKILL.md](../cable-board/SKILL.md). Machine checks: `typology assembly-graph REPO` (default `tmp/typology/assembly-graph.json`). Human viewer: `typology boards register` (wizard on a TTY) or `typology boards register REPO BOARD_ID --viewer PUBLIC_DIR` / `--all-slices --prefix PREFIX`. MUST regenerate after import edits that this change introduces.
8. **Fill catalog**: add subprograms, actuators, opRuns, bindings per [catalog/SKILL.md](../catalog/SKILL.md). Every subprogram and actuator MUST have a non-empty `objective`. Owned paths MUST exist as directories.
9. **Validate**: `typology validate REPO` (optional slice id). MUST fix every issue. MUST NOT ignore import or missing-path findings.
10. **Remediate**: `typology remediate REPO SLICE` when the job is one slice. MUST follow the returned `protocol`. MUST NOT refactor other slices in that pass.

## Core constraints

**CONSTRAINT:** Validate is fail-closed. A non-empty issue list means the catalog or repo is not done.

- MUST: run `typology validate REPO` after catalog or owned-path edits
- MUST NOT: claim success while validate prints issues

Enforcement: CLI exit non-zero when issues exist (`internal/cli` validate command)
Violation: STOP, fix the listed issues, re-run validate

CORRECT: `typology validate .` with empty issue output after a catalog change

PROHIBITED: editing `.typology/typology.yaml` and skipping validate

**CONSTRAINT:** Emit MUST NOT clobber human docs. Pages without `<!-- typology:generated -->` stay untouched.

- MUST: leave existing non-generated markdown in place
- MUST NOT: strip the marker to force a rewrite; MUST NOT hand-edit a generated page and leave the marker if you want emit to keep replacing it (remove the marker to take ownership)

Enforcement: `internal/emit/emit.go` skip when file exists and marker missing
Violation: STOP, restore the human page if emit overwrote it; keep the marker only on generated stubs

CORRECT: generated stub starts with `<!-- typology:generated -->`; human rewrite removes the marker

PROHIBITED: `typology emit` used to replace a finished human `overview.md` that still had the marker after substantial edits you meant to keep

**CONSTRAINT:** Remediate is one slice. The protocol from `remediate.Run` is mandatory for that pass.

- MUST: load that slice from the catalog; fix only packages that slice owns; re-validate
- MUST NOT: drive-by refactors on other slices in the same remediate pass

Enforcement: `typology remediate REPO SLICE` JSON/text `protocol` array; `validate` with `[SLICE]`
Violation: STOP, revert out-of-slice edits, finish the named slice

CORRECT: `typology remediate . billing` then only `internal/billing/...`

PROHIBITED: remediate `billing` then rewrite `internal/ledger` in the same pass

**CONSTRAINT:** Discover is a draft. Slice ids from package clusters are proposals.

- MUST: keep human-confirmed `.typology/typology.yaml` as source after the first confirm
- MUST NOT: re-discover over a confirmed catalog without an explicit replace request

Enforcement: operator intent; `discover` default output is `tmp/typology/typology.yaml`, which never touches the confirmed catalog
Violation: STOP, restore the confirmed catalog from git, discover to a temp `--out` if you need a diff

CORRECT: `typology discover .` writes the draft to `tmp/typology/typology.yaml`; review it, then copy or emit from `.typology/typology.yaml`

PROHIBITED: `typology discover . --out .typology/typology.yaml` onto a confirmed catalog with no backup

## Library equivalent

When the consumer already has a `catalog.Typology` in memory (no CLI):

```go
issues := validate.Run(validate.Options{RepoRoot: repo, Catalog: t})
rep, err := remediate.Run(remediate.Options{RepoRoot: repo, Catalog: t, SliceID: "billing"})
```

`validate.Run` with empty `RepoRoot` is structure-only. Path and import checks need the repo.

## Pre-completion checklist

- [ ] **Catalog skill applied:** YAML matches [catalog/SKILL.md](../catalog/SKILL.md)
      Method: structure validate clean
      Pass: no structure issues
      Fail: STOP, fix catalog, then CLI validate
- [ ] **Validate clean:** `typology validate REPO` (or scoped slice) reports no issues
      Method: CLI output empty of issue lines; exit 0
      Pass: exit 0
      Fail: STOP, fix each issue
- [ ] **Docs:** every `docs.pages[].path` exists after emit or hand authoring; every subprogram and actuator has its leaf page
      Method: validate DocPage and program-page findings
      Pass: none
      Fail: STOP, emit or create the file
- [ ] **Architecture brief:** the generated brief was reviewed and each finding was fixed or recorded as boundary debt
      Method: read `docs/architecture/typology.md`, confirm its inspected modules, and review the journey debt table
      Pass: no unexplained findings
      Fail: STOP, assign or record each finding
- [ ] **Remediate scope:** if `remediate` ran, diff is limited to that slice's owned paths
      Method: git diff paths vs slice `owns`
      Pass: no extra packages
      Fail: STOP, revert other slices
