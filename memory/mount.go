package memory

import (
	"net/http"

	"vantaloom.dev/plugins/agent-capabilities/sessiondirs"
	"vantaloom.dev/proto/gen/vantaloom/harness/v1/harnessv1connect"
	"vantaloom.dev/proto/gen/vantaloom/plugins/acp_host/v1/acp_hostv1connect"
	"vantaloom.dev/proto/gen/vantaloom/plugins/agent_memory/v1/agent_memoryv1connect"
	"vantaloom.dev/proto/gen/vantaloom/plugins/conversations/v1/conversationsv1connect"
	"vantaloom.dev/sdk/go/plugin"
	"vantaloom.dev/sdk/go/transport"
)

// Mount starts builtin.agent-memory, which implements AgentMemoryService: memory the way
// Claude Code keeps it (one file per memory, an index per folder) — per agent kind across its conversations, and per
// conversation —, the cross-agent `vantaloom_update_memory` tool (harness capability) and the turn context that
// hands the agent its indexes.
func Mount(env plugin.RuntimeEnv, _ *plugin.Scope, mux *http.ServeMux) error {
	var sessions sessiondirs.Resolver
	var convs conversationsv1connect.ConversationsServiceClient
	var host acp_hostv1connect.AcpHostServiceClient
	if env.KernelURL != "" {
		sessions = sessiondirs.FromKernel(env)
		convs = conversationsv1connect.NewConversationsServiceClient(env.CapabilityClient("conversations"), env.KernelURL)
		host = acp_hostv1connect.NewAcpHostServiceClient(env.CapabilityClient("acp-host"), env.KernelURL)
	}
	store, err := NewStoreWithContext(env.DataDir, sessions, convs, host)
	if err != nil {
		return err
	}
	opts := transport.DefaultHandlerOptions()
	path, h := agent_memoryv1connect.NewAgentMemoryServiceHandler(store, opts...)
	mux.Handle(path, h)
	tpath, th := acp_hostv1connect.NewAgentTurnContextServiceHandler(TurnContext{Store: store}, opts...)
	mux.Handle(tpath, th)
	cpath, ch := harnessv1connect.NewHarnessCapabilityServiceHandler(Capability{Store: store}, opts...)
	mux.Handle(cpath, ch)
	return nil
}
