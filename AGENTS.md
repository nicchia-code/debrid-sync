<!-- loom:begin -->
## loom: structured programming & AST code index

This project uses **loom** (`loom`) for zero-bootstrap AST code indexing, hierarchical on-trigger requirements (`.loom/requirements/**`), optional design notes (`.loom/context/**`), and symbol-anchored visual flows (`.loom/flows/*.yaml`).

**Before exploring or modifying code:**
- Prefer the MCP tools (`loom_explore`, `loom_symbol_refs`, `loom_file_outline`, `loom_read_symbol`, `loom_requirements`) — they work 100% offline over the SQLite FTS5 AST index (and upgrade automatically with optional LSP and Jev when configured):
  - `loom_explore` — ranked symbols, 1-hop callers/callees, exact code slices, related tests, design notes, and active requirements.
  - `loom_symbol_refs` — exhaustive ~2ms definitions + production/test call-sites (use instead of repeated grep/rg; pass `symbols: [...]` to batch multiple symbols in ONE call).
  - `loom_file_outline` — signatures + exact line ranges of large files before reading (pass `paths: [...]` to batch multiple files in ONE call).
  - `loom_read_symbol` — read just the target functions/types instead of entire files (pass `symbols: ["Sym", "file::Sym"]` to batch in ONE call).
  - `loom_requirements` — resolve applicable functional/technical requirements on-trigger.
- Or run via CLI: `loom explore`, `loom refs`, `loom outline`, `loom read`, `loom req tree`, `loom graph status`.

**Substantial new feature? Grill first — mandatory.** If a request would add a new module/service, introduce a cross-module dependency, add an external library/service, or create/change a requirement, use the `loom-grill` skill before writing any code: interview the user in rounds until the design is settled and confirmed. Skip only if the user explicitly says so.

**Requirements** live in `.loom/requirements/**` and are published as skills in `.agents/skills/` (read natively by Antigravity, Claude Code, Codex, and Cursor). Record new constraints with `loom req new` and run `loom sync`. Never edit generated `loom-req-*` folders directly.

**Visual flow canvas:** when asked to run `loom graph init` or map/refresh end-to-end flows in `.loom/flows/`, follow the `loom-graph` skill and finish with `loom graph seal` and `loom check`.
<!-- loom:end -->
