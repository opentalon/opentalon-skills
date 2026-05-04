# opentalon-skills

[![CI](https://github.com/opentalon/opentalon-skills/actions/workflows/ci.yml/badge.svg)](https://github.com/opentalon/opentalon-skills/actions/workflows/ci.yml)

An [OpenTalon](https://github.com/opentalon/opentalon) plugin that automatically extracts reusable skills from session traces, learning repeatable workflows so the assistant can replay them later.

## Overview

`opentalon-skills` observes completed task sessions and, when a run meets certain complexity thresholds, sends the execution trace to an LLM to produce a reusable YAML skill definition. Skills are stored in user-scoped memory and can be listed or deleted on demand.

The plugin runs as a gRPC subprocess managed by the OpenTalon host.

## How it works

```
                         OpenTalon Host
                    ┌──────────────────────┐
                    │                      │
                    │   User runs a task   │
                    │         │            │
                    │         v            │
                    │   Agent executes     │
                    │   tool calls         │
                    │         │            │
                    │         v            │
                    │   Run completes      │
                    │         │            │
                    └─────────┼────────────┘
                              │  gRPC: OnRunComplete(event)
                              v
               ┌──────────────────────────────┐
               │       opentalon-skills       │
               │                              │
               │  1. Skill-worthy?            │
               │     - >= N tool calls?       │
               │     - error recovery?        │
               │         │                    │
               │         │ yes                │
               │         v                    │
               │  2. Build tool trace         │
               │     (plugin, action, args,   │
               │      results, errors)        │
               │         │                    │
               │         v                    │
               │  3. LLM extracts skill ───────────> LLM
               │         │                    │  prompt + trace
               │         │ YAML skill         │
               │         v                    │
               │  4. Store in memory          │
               │     (prune oldest if full)   │
               └──────────────────────────────┘
```

### Skill extraction lifecycle

1. **Trigger** — The host calls `OnRunComplete` after every task session finishes. The plugin receives the full list of tool calls, the original user message, and the actor ID.

2. **Qualification** — The plugin decides whether the session is "skill-worthy" by checking two criteria:
   - **Tool-call count**: the session used at least `min_tool_calls` tools (default 5), indicating a non-trivial workflow.
   - **Error recovery**: a plugin that failed on one call later succeeded on a subsequent call, suggesting a retry/fix pattern worth capturing.

   If neither criterion is met, the session is skipped.

3. **Trace building** — The plugin serializes every tool call into a human-readable trace: plugin name, action, arguments, and result (or error). Long results are truncated to 300 characters to keep the prompt compact.

4. **LLM extraction** — The trace and the original user request are sent to an LLM via the host's `LLMComplete` API. The LLM is prompted to produce a YAML skill definition containing:
   - `name` — short kebab-case identifier
   - `trigger` — generalized version of the user request with placeholders
   - `steps` — ordered list of plugin/action pairs with descriptions
   - `preconditions` — what must be true for the skill to work
   - `error_handling` — recovery steps observed or recommended
   - `outcome` — expected result description

5. **Storage** — The YAML skill is written to user-scoped memory tagged with `"skill"`. If the user already has `max_skills` stored (default 50), the oldest skill is pruned before writing the new one.

### Querying and managing skills

Users interact with stored skills through two actions:

| Action   | Description                          | Access   |
|----------|--------------------------------------|----------|
| `list`   | List all learned skills for a user   | Any      |
| `delete` | Delete a skill by memory ID          | User only|

`list` reads all memories tagged `"skill"` for the given actor and formats them with their memory IDs. `delete` removes a single skill by ID and is restricted to the owning user.

## Configuration

Pass plugin config JSON with optional overrides:

```json
{
  "min_tool_calls": 5,
  "max_skills": 50
}
```

| Field            | Default | Description                                                             |
|------------------|---------|-------------------------------------------------------------------------|
| `min_tool_calls` | `5`     | Minimum tool calls in a session before skill extraction is attempted    |
| `max_skills`     | `50`    | Maximum stored skills per user; oldest is pruned when exceeded          |

## Development

```sh
go build ./...
go test -race -count=1 -v ./...
```
