# Agents

This module is a Go library and CLI. Humans read [README.md](README.md).

Typology guides agents on how to put code together: slices are bounded contexts, components are packages, bindings are allowed couplings. It is not a police tool for every edit. Day-to-day: update the catalog first, implement to match it, then validate.

One repository owns one Typology catalog and its architecture documentation. In a multi-module repository, `go.work` is dependency context, not Typology scope. The catalog's `scope.modules` list is authoritative; do not run a workspace-wide scan without an explicit scope.

**Load these skills before you write a catalog, call the library, or run the CLI:**

1. [.agents/skills/README.md](.agents/skills/README.md) (index)
2. [.agents/skills/journey/SKILL.md](.agents/skills/journey/SKILL.md) (first map, onboard, resume `.typology/typology-journey.md`)
3. [.agents/skills/docs/SKILL.md](.agents/skills/docs/SKILL.md) (fill and evaluate develop DocPages and program leaves)
4. [.agents/skills/catalog/SKILL.md](.agents/skills/catalog/SKILL.md) (model and YAML/Go catalog)
5. [.agents/skills/cli/SKILL.md](.agents/skills/cli/SKILL.md) (discover, emit, boards, validate, remediate)
6. [.agents/skills/cable-board/SKILL.md](.agents/skills/cable-board/SKILL.md) (cable board: `assembly-graph` / `boards register`, viewer, wrong-way cables)

Worked catalog: [testdata/tiny-module/.typology/typology.yaml](testdata/tiny-module/.typology/typology.yaml). Types: [pkg/catalog/types.go](pkg/catalog/types.go).

## Consumer repos (other libraries)

When another Go library adopts Typology, `typology emit REPO` installs the same agent setup in that repo:

- `.typology/typology.yaml`: confirmed catalog
- `.typology/README.md`: skills, commands, catalog-first workflow
- `AGENTS.md`: pointer to `.typology/README.md` (created or appended; keeps existing content)
- `tmp/typology/`: discover drafts only

Before running Typology commands in a consumer, register the CLI as a Go tool:

```bash
go run github.com/behaviorengineering/typology/cmd/typology@latest init .
go tool typology version
```

## Package layout

- Public API lives under `pkg/<domain>` (catalog, validate, architecture, assemblygraph, boardregistry, errors, roles, viewer).
- CLI stays in `cmd/typology` + `internal/cli`.
- MUST NOT scatter new public packages at the module root.


`init` updates the selected consumer module's `go.mod` and `go.sum`. It does not add the CLI to application imports or binaries. If `go.work` covers more than one module, pass the module path with `--module`; the command fails rather than choosing one.

After emit, agents in that repo start at `AGENTS.md` → `.typology/README.md` → skills. Full layout: [README.md](README.md) § Consumer setup. Use `--module PATH` only for first-map or focused runs; it does not transfer catalog ownership between repositories.

## Missions

This repository holds no missions. They are kept elsewhere, in a private repository. Before you start, continue or record a mission, find where they live in the mission hosts index in your Claude config. If this repository is not listed, invoke the run-mission skill, which asks where the missions live and adds the entry.

## Where agents find the skills

Skills live in `.agents/skills/`. Cursor and Codex read that folder themselves, and Claude Code finds each skill through a link in `.claude/skills/` that each computer makes for itself. Git doesn't track those links. A project that uses this module links them once with [.agents/BOOTSTRAP.md](.agents/BOOTSTRAP.md). It also links the Cursor rule.

Links MUST point at this module's `.agents/` tree, so updates follow the version in use. MUST NOT copy the files into a project unless links do not work there. MUST NOT paste Typology operator content into cursor-packs.

You MAY skip linking and Read the `SKILL.md` files in place from this file.

## SonarCloud

This repository is scanned by SonarCloud. The SonarCloud organization is `behaviorengineering`. The project key is `behaviorengineering_typology`.

SonarCloud uses Autoscan (automatic analysis) on `main` and on pull requests. The quality gate requires new-code security rating A.

This repository has no `providers/switchyard` submodule, so the Switchyard `sonar.exclusions` entry does not apply.
