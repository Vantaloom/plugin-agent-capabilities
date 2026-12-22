package rules

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"connectrpc.com/connect"

	commonv1 "vantaloom.dev/proto/gen/vantaloom/common/v1"
	acphostv1 "vantaloom.dev/proto/gen/vantaloom/plugins/acp_host/v1"
	rulesv1 "vantaloom.dev/proto/gen/vantaloom/plugins/agent_rules/v1"
	"vantaloom.dev/sdk/go/fsutil"
	"vantaloom.dev/sdk/go/plugin"
)

// systemRuleSlots lists the system-level rule files: Vantaloom's own global rules, then each external agent's
// writable user-level instruction files as its adapter declares them (created in place on first save).
func (s *Store) systemRuleSlots(ctx context.Context) ([]*rulesv1.RuleDocument, error) {
	cat, err := s.agentCatalog(ctx)
	if err != nil {
		return nil, err
	}
	sourcesByAgent := map[string][]*acphostv1.AgentContextSource{}
	if s.host != nil {
		lCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		res, err := s.host.ListAgentContextSources(lCtx, connect.NewRequest(&acphostv1.ListAgentContextSourcesRequest{
			Meta: &commonv1.CommandMeta{TargetNodeId: "local"},
		}))
		cancel()
		switch {
		case err != nil && !plugin.IsCapabilityUnavailable(err):
			return nil, fmt.Errorf("list the agents' rule files: %w", err)
		case err == nil:
			for _, a := range res.Msg.GetAgents() {
				sourcesByAgent[a.GetRuntimeId()] = a.GetSources()
			}
		}
	}

	var out []*rulesv1.RuleDocument
	for _, ag := range cat.list {
		if ag.isBuiltin {
			p := s.builtinGlobalRulePath()
			ex, content, rev, err := readRuleDiskState(p)
			if err != nil {
				return nil, err
			}
			out = append(out, &rulesv1.RuleDocument{
				AgentKind: ag.id,
				AgentName: ag.name,
				Name:      builtinRuleFileName,
				Path:      p,
				Exists:    ex,
				Writable:  true,
				Content:   content,
				Revision:  rev,
			})
			continue
		}
		for _, src := range sourcesByAgent[ag.id] {
			if src.GetKind() != "instructions" || !src.GetWritable() {
				continue
			}
			p := filepath.Clean(strings.TrimSpace(src.GetPath()))
			if p == "" || p == "." {
				continue
			}
			ex, content, rev, err := readRuleDiskState(p)
			if err != nil {
				return nil, err
			}
			out = append(out, &rulesv1.RuleDocument{
				AgentKind: ag.id,
				AgentName: ag.name,
				Name:      src.GetName(),
				Path:      p,
				Exists:    ex,
				Writable:  true,
				Content:   content,
				Revision:  rev,
			})
		}
	}
	return out, nil
}

func (s *Store) ListSystemRules(ctx context.Context, _ *connect.Request[rulesv1.ListSystemRulesRequest]) (*connect.Response[rulesv1.ListSystemRulesResponse], error) {
	rules, err := s.systemRuleSlots(ctx)
	if err != nil {
		return nil, rulesErr(err)
	}
	return connect.NewResponse(&rulesv1.ListSystemRulesResponse{Rules: rules}), nil
}

func (s *Store) SaveSystemRule(ctx context.Context, req *connect.Request[rulesv1.SaveSystemRuleRequest]) (*connect.Response[rulesv1.SaveSystemRuleResponse], error) {
	targetKind := strings.TrimSpace(req.Msg.GetAgentKind())
	targetPath := strings.TrimSpace(req.Msg.GetPath())
	if targetPath == "" {
		return nil, rulesErr(errBadRulePath)
	}
	slots, err := s.systemRuleSlots(ctx)
	if err != nil {
		return nil, rulesErr(err)
	}
	var allowed *rulesv1.RuleDocument
	for _, sl := range slots {
		if (targetKind == "" || sl.GetAgentKind() == targetKind) && fsutil.SameWorkspacePath(sl.GetPath(), targetPath) && sl.GetWritable() {
			allowed = sl
			break
		}
	}
	if allowed == nil {
		return nil, rulesErr(errBadRulePath)
	}
	s.mu.Lock()
	saved, err := writeRuleAtomic(allowed.GetPath(), req.Msg.GetContent(), req.Msg.GetExpectedRevision())
	s.mu.Unlock()
	if err != nil {
		return nil, rulesErr(err)
	}
	saved.AgentKind = allowed.GetAgentKind()
	saved.AgentName = allowed.GetAgentName()
	saved.Name = allowed.GetName()
	return connect.NewResponse(&rulesv1.SaveSystemRuleResponse{Rule: saved}), nil
}
