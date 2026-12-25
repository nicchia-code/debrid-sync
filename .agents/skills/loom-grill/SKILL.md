---
name: loom-grill
description: Mandatory before implementing a substantial new feature in a loom project (new module, new cross-module dependency, new external service/library, or a new or changed requirement), and whenever the user says "grill me". Interview the user in rounds until the design is settled, then record the outcome in loom.
---

# loom-grill

Before building a substantial feature, interview the user until you share the
same understanding of it. Do not write code before the user confirms.

## When it is mandatory

A request is a **substantial feature** if implementing it would do any of:
- add a new top-level module, service, or data store;
- introduce a new dependency between different modules;
- introduce an external service, library, or framework;
- create or change a project-wide requirement (`loom req`).

Check it, don't guess: query the codebase with `loom_explore`, `loom_symbol_refs`,
`loom_requirements`, or `loom graph status`. Bug fixes, refactors inside one
module, copy changes, and tasks the user fully specified are not substantial.
If you are unsure, it is substantial. If the user explicitly says to skip the
grilling, skip it and say so.

## How to grill

Treat the feature as a **design tree**: each decision opens the decisions that
depend on it. The **frontier** is every open decision whose prerequisites are
settled.

Work in rounds. Each round, ask the whole frontier at once, putting your
recommended answer first.

If your harness provides a dedicated interactive question tool (e.g.
`ask_question`, `AskUserQuestion`), **always use it** instead of plain text,
prefixing the recommended option with `(Recommended)`.

Use the numbered text format **only as a fallback** when no dedicated question
tool is available, worded so that `"yes"` accepts your recommendations:

```
❓ **Q1** - **<title>**: <question, options if any>

➡️ <recommended answer>

---

❓ **Q2** - ...
```

Wait for the answers, recompute the frontier, ask the next round. A question
that depends on another question still open belongs to a later round.

Facts are your job, decisions are the user's. Never ask what the repo, the
AST index, or the tools can tell you: look it up (`loom_explore`,
`loom_symbol_refs`, `loom_read_symbol`, `loom_requirements`). Always cover,
when relevant:
- where the feature lives: existing modules/files to extend vs new modules;
- boundaries and dependencies it adds;
- conflicts with existing `.loom/requirements/**` rules;
- new project-wide constraints or `.loom/context/` design rationale it implies;
- data, failure modes, and what is explicitly out of scope.

The grilling ends when the frontier is empty: every branch visited, nothing
silently assumed. Summarize the decisions and ask the user to confirm.

## Record the outcome

After the user confirms, before or together with the implementation:
- every new project-wide constraint → `loom req new <id> --description "Use when ...: ..."` + `loom sync`;
- optional non-obvious architectural "why" → `.loom/context/<topic>.md`;
- after implementing, refresh any affected `.loom/flows/*.yaml` (`loom graph seal`) and finish with `loom check`.

Adapted from the `grilling` skill in mattpocock/skills (MIT).
