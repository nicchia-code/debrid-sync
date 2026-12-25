---
name: loom-requirements
description: Use when the user states a project-wide constraint or decision (framework, library, convention) that future agents must follow: record it as a loom requirement in .loom/requirements/.
---

# loom requirements

A requirement is a project-wide constraint every agent must respect ("the
frontend uses Next.js App Router", "keep indexing language-agnostic", "money is
integer cents"). Its source lives in `.loom/requirements/<id>.md` (flat or
hierarchical folders like `security/auth/token-validation.md`).

`loom sync` publishes each requirement as an on-trigger Agent Skill
`loom-req-<slug>` in `.agents/skills/` (read natively by Antigravity, Claude
Code, Codex, and Cursor), and `loom` also matches requirements automatically
offline via path globs + BM25 on `loom_explore`, `loom_requirements`, and the
`PreInvocation` hook.

## File format

```markdown
---
description: Use when writing or changing frontend code: the app uses Next.js App Router, never the pages router.
severity: must
paths:
  - src/app/**
---
Rules, rationale, examples, links.
```

The `description` decides when the skill is triggered. Write it as
`"Use when <situation>: <what is imposed>"`. Name concrete situations (file
types, tasks, libraries). Max 1024 characters.

## Commands

```sh
loom req new <id> --description "Use when ...: ..." --path "src/**" --body "Details"
loom req tree       # hierarchical tree view
loom req ls         # flat list
loom sync           # regenerate .agents/skills/loom-req-*
loom check          # validate config, requirements, flows, and symbol anchors
```

Never edit generated `loom-req-*` folders directly: edit
`.loom/requirements/<id>.md` and run `loom sync`. Record a requirement only for
decisions the user made or confirmed, not for your own preferences.
