---
name: mpcm
description: Use mpcm to initialize and manage project context, module designs, and tasks for coding work.
---

# mpcm

Use `~/.local/bin/mpcm` to manage the project's `.project` workspace. Check the CLI and relevant subcommand's `--help` for supported options. Use `--root` for a workspace outside the current directory. Do not edit the SQLite database directly.

## Initialize a project

When asked to set up project management, inspect the existing repository and the user's requirements. Determine the objective, technology, constraints, modules, and dependencies from that evidence; ask only for decisions that cannot reasonably be inferred. Do not ask the user to write YAML or Markdown. Generate the input files yourself in a temporary directory, keeping existing project files intact. If an mpcm workspace already exists, inspect it with `project info`, `module list`, and `status` instead of reinitializing it.

Create project YAML with `schemaVersion: 1`, `id`, `name`, `objective`, `technology` (string map), `constraints` (string list), and `modules` (each has `id`, `name`, and `dependencies` list). IDs use letters, digits, `_` or `-`, start with a letter or digit, and are at most 64 characters. Module dependencies must exist and be acyclic. Initialize with `mpcm init --file <project.yaml>`.

For each module, write a Markdown design with stable section markers immediately after headings, for example:

```markdown
## API
<!-- pcm:section=api -->
Describe the API here.
```

Write a task YAML file with `schemaVersion: 1`, `moduleId`, and a `tasks` list. Each task needs a globally unique `id`, `title`, `description`, `designRefs` (list of `{module, section}`), and `acceptanceCriteria` (list of strings). Include `dependencies` (task IDs) and `priority` (`high`, `normal`, or `low`) as appropriate; empty lists must be explicit where required. References must match the actual design sections and dependencies must not form cycles. Do not invent unsupported requirements or acceptance results.

Import each module with `mpcm module import <module-id> --design <design.md> --tasks <tasks.yaml>`, then run `mpcm validate` and resolve reported errors. Imported definitions live in `.project`; temporary input files are not the authoritative workspace. Report what was created and any unresolved assumptions.

## Continue work

Use `status`, `task get`, and `task next` to inspect progress, and `task claim` to claim a task when appropriate. Use `task context` and `module design` to retrieve relevant context; these capabilities are still under development, so verify that necessary information is present. Follow command help and actual returned versions when updating task status. Record real evidence for review; do not claim unperformed tests passed. Local SQLite state is not transferred by copying definitions; cross-machine state sync is not yet available. `mpcm-view` provides human-readable output.
