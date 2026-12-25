---
name: loom-graph
description: Use when asked to run `loom graph init` or map, create, or refresh visual n8n-style end-to-end flows in `.loom/flows/*.yaml`: reads AST-discovered unmapped entrypoints and 2-3 hop call chains, writes schematic 4-7 step symbol-anchored flows without editing source code, and seals hashes with `loom graph seal`.
---

# loom graph: Visual Flow Mapping

Build and maintain concise, symbol-anchored end-to-end flows in `.loom/flows/*.yaml` grounded 100% in the AST index.

## Procedure

1. **Inspect AST entrypoints & current flow health** (do NOT grep blindly):
   - Run `loom graph status --json` (or `loom graph status`) to list all existing flows (`fresh`/`stale`/`invalid`) and every `unmapped_entrypoint` (HTTP routes, Next.js `route.ts`, Server Actions, CLI commands, cron/jobs, UI pages) complete with 2–3 hop AST `call_chain` traces.
2. **Verify real handlers with surgical MCP tools**:
   - Use `loom_read_symbol(symbols: [...])` and `loom_symbol_refs(symbols: [...])` to inspect the actual entrypoints and downstream steps before authoring YAML.
   - Never modify application source code during flow mapping.
3. **Author schematic 4–7 step flows** in `.loom/flows/<kebab-id>.yaml`:
   - Write labels and summaries in the user's language.
   - **Always anchor steps with `symbol:`** (e.g. `file: internal/ig/cli/root.go`, `symbol: newInitCmd`) so line shifts above the function auto-heal without marking the flow `stale`.
   - Use standard step kinds: `trigger`, `ui`, `auth`, `validate`, `logic`, `db_read`, `db_write`, `external`, `response`, `error`.
   - Attach related automated test commands under `tests:` when available.
4. **Seal & verify**:
   - Run `loom graph seal` to compute normalized AST symbol body hashes and SHA-256 source digests.
   - Run `loom check` and confirm `0 errors, 0 warnings`.
   - Verify `loom graph status` shows the flows as `fresh` and `unmapped_entrypoints` decreased.
