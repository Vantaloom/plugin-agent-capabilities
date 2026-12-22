// The skills, rules, memory and MCP servers Vantaloom gives to every agent: four plugins in one program.
package main

import (
	"vantaloom.dev/plugins/agent-capabilities/mcp"
	"vantaloom.dev/plugins/agent-capabilities/memory"
	"vantaloom.dev/plugins/agent-capabilities/rules"
	"vantaloom.dev/plugins/agent-capabilities/skills"
	"vantaloom.dev/sdk/go/plugin"
)

func main() {
	plugin.RunSuite(map[string]plugin.MountFunc{
		"builtin.agent-skills": skills.Mount,
		"builtin.agent-rules":  rules.Mount,
		"builtin.agent-memory": memory.Mount,
		"builtin.agent-mcp":    mcp.Mount,
	})
}
