# opentalon-skills

[![CI](https://github.com/opentalon/opentalon-skills/actions/workflows/ci.yml/badge.svg)](https://github.com/opentalon/opentalon-skills/actions/workflows/ci.yml)

An [OpenTalon](https://github.com/opentalon/opentalon) plugin that automatically extracts reusable skills from session traces, learning repeatable workflows so the assistant can replay them later.

## Overview

`opentalon-skills` observes completed task sessions and, when a run meets complexity thresholds (tool-call count or error-recovery patterns), sends the execution trace to an LLM to produce a YAML skill definition. Skills are stored in user-scoped memory and can be listed or deleted on demand.

The plugin runs as a gRPC subprocess managed by the OpenTalon host.

## Actions

| Action   | Description                          | Access   |
|----------|--------------------------------------|----------|
| `list`   | List all learned skills for a user   | Any      |
| `delete` | Delete a skill by memory ID          | User only|

## Configuration

Pass plugin config JSON with optional overrides:

```json
{
  "min_tool_calls": 5,
  "max_skills": 50
}
```

- **min_tool_calls** — minimum tool calls in a session before skill extraction is attempted (default `5`).
- **max_skills** — maximum stored skills per user; oldest is pruned when exceeded (default `50`).

## Development

```sh
go build ./...
go test -race -count=1 -v ./...
```
