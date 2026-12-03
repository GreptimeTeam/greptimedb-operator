# Agent Resources

Shared resources for coding agents (Codex, Claude Code, ...) and contributors
working on the GreptimeDB Operator.

## Skills

Shared agent skills live in `.agents/skills`.

- Codex automatically discovers repo skills from `.agents/skills`.
- Claude Code reads the same skills through `.claude/skills`, which is a symlink
  to this directory.
- Add or update shared skills under `.agents/skills/<skill-name>/SKILL.md`.
- If a new skill does not appear, restart the agent or start a new thread.

## Architecture invariants

[`architecture-invariants.md`](architecture-invariants.md) lists repo-wide rules
that are easy to violate and expensive to get wrong (CRD compatibility, the
deployer interface, status/finalizer handling, component naming and ports).

## Generated files

[`generated-files.md`](generated-files.md) lists tool-generated artifacts that
must not be hand-edited (CRDs, deepcopy, generated clients, API reference docs,
manifests bundle).
