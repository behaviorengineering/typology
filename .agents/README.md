# Typology skills for AI agents

Portable agent pack for Typology: journey, catalog, CLI, docs, and cable-board skills (`assembly-graph` / `boards register`), plus Cursor rules under `rules/` (slice domain language).

Canonical source lives here. Inside this repository, agents find the skills without any setup. A project that uses it links them by following [BOOTSTRAP.md](BOOTSTRAP.md). MUST NOT move these bodies into cursor-packs; hosts link here.

**Minimal prompt:**

> Link the Typology skills using BOOTSTRAP.md

**Example (Cursor, dependency or nested checkout):**

> Execute `.agents/BOOTSTRAP.md`. Resolve module with `go list -m -f '{{.Dir}}' github.com/behaviorengineering/typology`.

Skills index: [skills/README.md](skills/README.md). Entry for agents: [../AGENTS.md](../AGENTS.md).
