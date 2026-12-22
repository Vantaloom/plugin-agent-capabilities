package memory

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"connectrpc.com/connect"

	harnessv1 "vantaloom.dev/proto/gen/vantaloom/harness/v1"
	"vantaloom.dev/proto/gen/vantaloom/harness/v1/harnessv1connect"
	memoryv1 "vantaloom.dev/proto/gen/vantaloom/plugins/agent_memory/v1"
)

const (
	pluginID         = "builtin.agent-memory"
	updateMemoryTool = "vantaloom_update_memory"
)

// Capability contributes vantaloom_update_memory to the harness (and through it to every agent's Vantaloom MCP
// mount outside official subscription — a cross-agent tool, so direct-mode agents get it too). It saves or deletes
// one memory (H10, Claude Code's memdir: one file per memory, the index rewritten); system memory is the calling
// agent's own (the harness says which kind of agent calls).
type Capability struct {
	harnessv1connect.UnimplementedHarnessCapabilityServiceHandler
	Store *Store
}

const updateMemorySchema = `{"type":"object","properties":{` +
	`"action":{"type":"string","enum":["save","delete"],"description":"save: write a memory (an existing name is updated); delete: remove one"},` +
	`"scope":{"type":"string","enum":["system","session"],"description":"system = your memory across all your conversations; session = this conversation only"},` +
	`"name":{"type":"string","description":"short name of the memory (save: the same name updates it; delete: which one)"},` +
	`"description":{"type":"string","description":"save: one line saying what it is about — used to decide relevance in future conversations, so be specific"},` +
	`"type":{"type":"string","enum":["user","feedback","project","reference"],"description":"save: the kind of memory (see the memory instructions)"},` +
	`"content":{"type":"string","description":"save: the memory itself; for feedback and project, the rule or fact, then **Why:** and **How to apply:** lines"}` +
	`},"required":["action","scope","name"]}`

func (c Capability) DescribeCapabilities(context.Context, *connect.Request[harnessv1.DescribeCapabilitiesRequest]) (*connect.Response[harnessv1.DescribeCapabilitiesResponse], error) {
	return connect.NewResponse(&harnessv1.DescribeCapabilitiesResponse{
		PluginId:      pluginID,
		PluginVersion: "3.0.0",
		Tools: []*harnessv1.CapabilityToolDescriptor{{
			Name:  updateMemoryTool,
			Title: "Update Memory",
			Description: "Save or delete one memory in the memory Vantaloom keeps for you (the indexes in <vantaloom_memory>). One memory per " +
				"name: save writes it (the same name updates it), delete removes it; the index is kept for you. Record durable facts about " +
				"the user, their feedback, the project and where things are — not progress notes or what the code already says. " +
				"scope \"system\" is your memory across all your conversations; \"session\" is only this conversation. " +
				"Conversations see the change from their next user message.",
			InputSchemaJson: updateMemorySchema,
			// Its own notebook, not the workspace: allowed in approval and unrestricted modes without asking.
			RiskLevel:     harnessv1.CapabilityRiskLevel_CAPABILITY_RISK_LEVEL_WORKSPACE_WRITE,
			OwnerPluginId: pluginID,
			CrossAgent:    true,
		}},
	}), nil
}

func (c Capability) InvokeCapabilityTool(ctx context.Context, req *connect.Request[harnessv1.InvokeCapabilityToolRequest]) (*connect.Response[harnessv1.InvokeCapabilityToolResponse], error) {
	if req.Msg.GetToolName() != updateMemoryTool {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("unknown tool %q", req.Msg.GetToolName()))
	}
	var args struct {
		Action      string `json:"action"`
		Scope       string `json:"scope"`
		Name        string `json:"name"`
		Description string `json:"description"`
		Type        string `json:"type"`
		Content     string `json:"content"`
	}
	if err := json.Unmarshal([]byte(req.Msg.GetArgumentsJson()), &args); err != nil {
		return toolError("invalid arguments: " + err.Error()), nil
	}
	t := target{agentKind: req.Msg.GetAgentKind(), convID: req.Msg.GetConversationId()}
	switch strings.TrimSpace(args.Scope) {
	case "session":
		t.scope = memoryv1.MemoryScope_MEMORY_SCOPE_SESSION
	case "system":
		t.scope = memoryv1.MemoryScope_MEMORY_SCOPE_SYSTEM
	default:
		return toolError(`scope must be "system" or "session"`), nil
	}
	name := strings.TrimSpace(args.Name)
	if name == "" {
		return toolError("name is required"), nil
	}
	switch strings.TrimSpace(args.Action) {
	case "save":
		typ := parseType(args.Type)
		if typeName(typ) == "" {
			return toolError(`type must be "user", "feedback", "project" or "reference"`), nil
		}
		e, err := c.Store.save(ctx, t, "", &memoryv1.MemoryEntry{Name: name, Description: args.Description, Type: typ, Content: args.Content})
		if err != nil {
			return toolError(err.Error()), nil
		}
		return toolText(fmt.Sprintf("Saved %s memory %q (%s) at %s.", args.Scope, e.GetName(), e.GetFile(), e.GetPath())), nil
	case "delete":
		e, err := c.Store.remove(ctx, t, "", name)
		if err != nil {
			return toolError(fmt.Sprintf("%s: %q", err.Error(), name)), nil
		}
		return toolText(fmt.Sprintf("Deleted %s memory %q (%s).", args.Scope, e.GetName(), e.GetFile())), nil
	default:
		return toolError(`action must be "save" or "delete"`), nil
	}
}

func toolText(text string) *connect.Response[harnessv1.InvokeCapabilityToolResponse] {
	return connect.NewResponse(&harnessv1.InvokeCapabilityToolResponse{ContentText: text})
}

func toolError(text string) *connect.Response[harnessv1.InvokeCapabilityToolResponse] {
	return connect.NewResponse(&harnessv1.InvokeCapabilityToolResponse{ContentText: text, IsError: true})
}
