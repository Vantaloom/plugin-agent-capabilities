package rules

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"

	commonv1 "vantaloom.dev/proto/gen/vantaloom/common/v1"
	acphostv1 "vantaloom.dev/proto/gen/vantaloom/plugins/acp_host/v1"
	conversationsv1 "vantaloom.dev/proto/gen/vantaloom/plugins/conversations/v1"
	"vantaloom.dev/sdk/go/acp/adapterkit"
	"vantaloom.dev/sdk/go/plugin"
)

// baseAgentMeta is what one base agent declares about its rule files (adapterkit.Spec → AgentRuntimeDescriptor).
type baseAgentMeta struct {
	id                  string
	name                string
	sortOrder           int32
	isBuiltin           bool
	workspaceRuleFiles  []string
	workspaceFirstWins  bool
	injectInTurnContext bool
}

// agentCatalog is one read of acp-host's agent list: the base agents in display order, by id, and every runtime's
// base (derived agents read what their base reads).
type agentCatalog struct {
	list     []baseAgentMeta
	byID     map[string]baseAgentMeta
	rtToBase map[string]string
}

// ownAgentWithoutHost is Vantaloom's own agent as its adapter declares it, used only when acp-host is not there to
// ask (switched off, or no kernel in tests): then no agent runs, and the settings page still shows Vantaloom's global
// rule file, which this plugin owns.
var ownAgentWithoutHost = baseAgentMeta{
	id:                  "vantaloom",
	name:                "Vantaloom",
	sortOrder:           1,
	isBuiltin:           true,
	workspaceRuleFiles:  []string{builtinRuleFileName, "AGENTS.md"},
	workspaceFirstWins:  true,
	injectInTurnContext: true,
}

// agentCatalog asks acp-host once. acp-host switched off is not an error (Vantaloom's own agent only); any other
// failure is (R3: no silent fallback that would hide every other agent's rules).
func (s *Store) agentCatalog(ctx context.Context) (agentCatalog, error) {
	cat := agentCatalog{byID: map[string]baseAgentMeta{}, rtToBase: map[string]string{}}
	if s.host != nil {
		rCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		res, err := s.host.ListAgentRuntimes(rCtx, connect.NewRequest(&acphostv1.ListAgentRuntimesRequest{
			Target: &commonv1.NodeTarget{NodeId: "local"},
		}))
		cancel()
		switch {
		case err != nil && !plugin.IsCapabilityUnavailable(err):
			return agentCatalog{}, fmt.Errorf("list the agents: %w", err)
		case err == nil:
			for _, rt := range res.Msg.GetRuntimes() {
				id := strings.TrimSpace(rt.GetId())
				if id == "" {
					continue
				}
				cat.rtToBase[id] = adapterkit.ResolveBaseRuntimeID(id, rt.GetBaseRuntimeId())
				if rt.GetIsDerivedProfile() || rt.GetIsCustomClient() {
					continue
				}
				cat.byID[id] = baseAgentMeta{
					id:                  id,
					name:                rt.GetName(),
					sortOrder:           rt.GetSortOrder(),
					isBuiltin:           rt.GetKind() == acphostv1.AgentRuntimeKind_AGENT_RUNTIME_KIND_BUILTIN,
					workspaceRuleFiles:  slices.Clone(rt.GetWorkspaceRuleFiles()),
					workspaceFirstWins:  rt.GetWorkspaceRuleFirstWins(),
					injectInTurnContext: rt.GetInjectRulesInTurnContext(),
				}
			}
		}
	}
	if len(cat.byID) == 0 {
		cat.byID[ownAgentWithoutHost.id] = ownAgentWithoutHost
	}
	for _, m := range cat.byID {
		cat.list = append(cat.list, m)
	}
	slices.SortFunc(cat.list, func(a, b baseAgentMeta) int {
		return cmp.Or(cmp.Compare(a.sortOrder, b.sortOrder), cmp.Compare(a.id, b.id))
	})
	return cat, nil
}

// baseIDOf is the base agent a runtime (or derived agent) belongs to.
func (c agentCatalog) baseIDOf(runtimeID, explicitBaseID string) string {
	if b := strings.TrimSpace(explicitBaseID); b != "" {
		return strings.ToLower(b)
	}
	rt := strings.TrimSpace(runtimeID)
	if mapped := strings.TrimSpace(c.rtToBase[rt]); mapped != "" {
		return mapped
	}
	return adapterkit.ResolveBaseRuntimeID(rt, "")
}

// workspaceRuleFiles is every workspace rule file name any agent reads, each once (a workspace shows all of them;
// the conversation's own agent's are marked active).
func (c agentCatalog) workspaceRuleFiles() []string {
	var out []string
	for _, ag := range c.list {
		for _, rf := range ag.workspaceRuleFiles {
			if rf != "" && !slices.Contains(out, rf) {
				out = append(out, rf)
			}
		}
	}
	return out
}

// conversationAgent is the conversation's base agent and workspace folders.
func (s *Store) conversationAgent(ctx context.Context, cat agentCatalog, convID string) (baseAgentMeta, []string, error) {
	if s.convs == nil {
		return cat.byID["vantaloom"], nil, nil
	}
	cCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	res, err := s.convs.GetConversation(cCtx, connect.NewRequest(&conversationsv1.GetConversationRequest{
		Target:         &commonv1.NodeTarget{NodeId: "local"},
		ConversationId: convID,
	}))
	cancel()
	if err != nil {
		return baseAgentMeta{}, nil, err
	}
	conv := res.Msg.GetConversation()
	baseID := cat.baseIDOf(conv.GetRuntime(), "")
	meta, ok := cat.byID[baseID]
	if !ok {
		meta = baseAgentMeta{id: baseID, name: baseID}
	}
	return meta, slices.Clone(conv.GetWorkspaceRoots()), nil
}
