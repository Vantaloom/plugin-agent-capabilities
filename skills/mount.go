package skills

import (
	"net/http"

	"vantaloom.dev/plugins/agent-capabilities/sessiondirs"
	"vantaloom.dev/proto/gen/vantaloom/plugins/acp_host/v1/acp_hostv1connect"
	"vantaloom.dev/proto/gen/vantaloom/plugins/agent_skills/v1/agent_skillsv1connect"
	"vantaloom.dev/sdk/go/plugin"
	"vantaloom.dev/sdk/go/transport"
)

// Mount starts builtin.agent-skills, which implements AgentSkillsService: Vantaloom's own
// skills, system-level (<data>/agent-skills/skills, shared by every conversation) and session-level (the
// conversation folder's capabilities/skills), and the turn context that lists them to every agent at the next user
// turn.
func Mount(env plugin.RuntimeEnv, _ *plugin.Scope, mux *http.ServeMux) error {
	var sessions sessiondirs.Resolver
	var extSources acp_hostv1connect.AcpHostServiceClient
	if env.KernelURL != "" {
		sessions = sessiondirs.FromKernel(env)
		extSources = acp_hostv1connect.NewAcpHostServiceClient(env.CapabilityClient("acp-host"), env.KernelURL)
	}
	store, err := NewStoreWithExternal(env.DataDir, sessions, extSources)
	if err != nil {
		return err
	}
	path, h := agent_skillsv1connect.NewAgentSkillsServiceHandler(store, transport.DefaultHandlerOptions()...)
	mux.Handle(path, h)
	tpath, th := acp_hostv1connect.NewAgentTurnContextServiceHandler(TurnContext{Store: store}, transport.DefaultHandlerOptions()...)
	mux.Handle(tpath, th)
	return nil
}
