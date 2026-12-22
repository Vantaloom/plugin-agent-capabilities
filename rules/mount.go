package rules

import (
	"net/http"

	"vantaloom.dev/proto/gen/vantaloom/plugins/acp_host/v1/acp_hostv1connect"
	"vantaloom.dev/proto/gen/vantaloom/plugins/agent_rules/v1/agent_rulesv1connect"
	"vantaloom.dev/proto/gen/vantaloom/plugins/conversations/v1/conversationsv1connect"
	"vantaloom.dev/sdk/go/plugin"
	"vantaloom.dev/sdk/go/transport"
)

// Mount starts builtin.agent-rules, which implements AgentRulesService:
//   - System-level rules: Vantaloom's own global rule file (<data>/agent-rules/vantaloom.md) plus each external ACP
//     agent's user-level instruction files (CLAUDE.md, AGENTS.md, GEMINI.md), discovered declaratively through acp-host
//     and written back in-place with revision conflict protection.
//   - Project-level rules (session settings only): workspace instruction files (vantaloom.md, AGENTS.md, CLAUDE.md,
//     GEMINI.md...) marked by which files this conversation's agent actively reads.
//   - Turn-context injection (`agent.turn-context.rules`): fingerprinted rule delivery for agents that declare
//     `inject_rules_in_turn_context = true` (Vantaloom's built-in agent; external agents read their files natively).
func Mount(env plugin.RuntimeEnv, _ *plugin.Scope, mux *http.ServeMux) error {
	var host acp_hostv1connect.AcpHostServiceClient
	var convs conversationsv1connect.ConversationsServiceClient
	if env.KernelURL != "" {
		host = acp_hostv1connect.NewAcpHostServiceClient(env.CapabilityClient("acp-host"), env.KernelURL)
		convs = conversationsv1connect.NewConversationsServiceClient(env.CapabilityClient("conversations"), env.KernelURL)
	}
	store, err := NewStore(env.DataDir, host, convs)
	if err != nil {
		return err
	}
	opts := transport.DefaultHandlerOptions()
	path, h := agent_rulesv1connect.NewAgentRulesServiceHandler(store, opts...)
	mux.Handle(path, h)
	tpath, th := acp_hostv1connect.NewAgentTurnContextServiceHandler(TurnContext{Store: store}, opts...)
	mux.Handle(tpath, th)
	return nil
}
