# Agent capabilities

What Vantaloom gives to every agent: skills, rules, memory, MCP servers, tools to install and debug Vantaloom plugins, and hooks. One package of plugins that can be switched off one by one.

| Directory | |
| --- | --- |
| `skills/`, `rules/`, `memory/`, `mcp/` | The backends in Go. `main.go` puts them into one program, each still runs in a process of its own. |
| `plugins/<plugin id>/` | Manifest and interface of each plugin. |
| `ui/` | Interface code the plugins share. |

- Local development expects the main repository checked out at `../../Vantaloom-ui`: the Go SDK, the generated protocol code and the interface SDK come from there.
- Built and released across 6 platforms (`linux/darwin/windows × amd64/arm64`) by the shared release workflow (`release-plugin.yml` on the `plugin-sdk` branch of `Vantaloom/Vantaloom-plugins`).
- Until 3.0.1 the plugins were separate repositories: `plugin-agent-skills`, `plugin-agent-rules`, `plugin-agent-memory`, `plugin-agent-mcp`.
