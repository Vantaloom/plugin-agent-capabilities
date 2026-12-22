package rules

import (
	"context"
	"path/filepath"
	"strings"

	"connectrpc.com/connect"

	rulesv1 "vantaloom.dev/proto/gen/vantaloom/plugins/agent_rules/v1"
	"vantaloom.dev/sdk/go/fsutil"
)

// sessionRuleContext is the conversation's agent and workspaces, plus every rule file name any agent reads.
func (s *Store) sessionRuleContext(ctx context.Context, convID string) (baseAgentMeta, []string, []string, error) {
	cat, err := s.agentCatalog(ctx)
	if err != nil {
		return baseAgentMeta{}, nil, nil, err
	}
	meta, roots, err := s.conversationAgent(ctx, cat, convID)
	if err != nil {
		return baseAgentMeta{}, nil, nil, err
	}
	return meta, roots, cat.workspaceRuleFiles(), nil
}

func buildWorkspaceRules(agentMeta baseAgentMeta, roots []string, allRelFiles []string) ([]*rulesv1.RuleDocument, error) {
	agentFiles := map[string]int{}
	for idx, rf := range agentMeta.workspaceRuleFiles {
		agentFiles[rf] = idx + 1
	}

	var out []*rulesv1.RuleDocument
	for _, rawRoot := range roots {
		wsRoot := filepath.Clean(strings.TrimSpace(rawRoot))
		if wsRoot == "" || wsRoot == "." {
			continue
		}
		var orderedRels []string
		added := map[string]bool{}
		for _, rf := range agentMeta.workspaceRuleFiles {
			if !added[rf] {
				added[rf] = true
				orderedRels = append(orderedRels, rf)
			}
		}
		for _, rf := range allRelFiles {
			if !added[rf] {
				added[rf] = true
				orderedRels = append(orderedRels, rf)
			}
		}

		firstActiveChosen := false
		for _, rel := range orderedRels {
			full := filepath.Join(wsRoot, filepath.FromSlash(rel))
			ex, content, rev, err := readRuleDiskState(full)
			if err != nil {
				return nil, err
			}
			isAgentFile := agentFiles[rel] > 0
			if !ex && !isAgentFile {
				continue
			}
			active := false
			if ex && isAgentFile {
				if agentMeta.workspaceFirstWins {
					if !firstActiveChosen {
						active = true
						firstActiveChosen = true
					}
				} else {
					active = true
				}
			}
			out = append(out, &rulesv1.RuleDocument{
				AgentKind:        agentMeta.id,
				AgentName:        agentMeta.name,
				Name:             rel,
				Path:             full,
				WorkspaceRoot:    wsRoot,
				Exists:           ex,
				Writable:         true,
				ActiveForSession: active,
				Content:          content,
				Revision:         rev,
			})
		}
	}
	return out, nil
}

func (s *Store) ListSessionRules(ctx context.Context, req *connect.Request[rulesv1.ListSessionRulesRequest]) (*connect.Response[rulesv1.ListSessionRulesResponse], error) {
	convID := strings.TrimSpace(req.Msg.GetConversationId())
	if convID == "" {
		return nil, rulesErr(errNeedConv)
	}
	agentMeta, roots, allRelFiles, err := s.sessionRuleContext(ctx, convID)
	if err != nil {
		return nil, rulesErr(err)
	}
	docs, err := buildWorkspaceRules(agentMeta, roots, allRelFiles)
	if err != nil {
		return nil, rulesErr(err)
	}
	return connect.NewResponse(&rulesv1.ListSessionRulesResponse{
		AgentKind:      agentMeta.id,
		AgentName:      agentMeta.name,
		WorkspaceRoots: roots,
		Rules:          docs,
	}), nil
}

func (s *Store) SaveSessionRule(ctx context.Context, req *connect.Request[rulesv1.SaveSessionRuleRequest]) (*connect.Response[rulesv1.SaveSessionRuleResponse], error) {
	convID := strings.TrimSpace(req.Msg.GetConversationId())
	if convID == "" {
		return nil, rulesErr(errNeedConv)
	}
	targetPath := strings.TrimSpace(req.Msg.GetPath())
	if targetPath == "" {
		return nil, rulesErr(errBadRulePath)
	}
	agentMeta, roots, allRelFiles, err := s.sessionRuleContext(ctx, convID)
	if err != nil {
		return nil, rulesErr(err)
	}
	var matchedRoot, matchedRel string
	for _, rawRoot := range roots {
		wsRoot := filepath.Clean(strings.TrimSpace(rawRoot))
		if wsRoot == "" || wsRoot == "." {
			continue
		}
		for _, rel := range allRelFiles {
			candidate := filepath.Join(wsRoot, filepath.FromSlash(rel))
			if fsutil.SameWorkspacePath(candidate, targetPath) {
				matchedRoot = wsRoot
				matchedRel = rel
				break
			}
		}
		if matchedRoot != "" {
			break
		}
	}
	if matchedRoot == "" {
		return nil, rulesErr(errBadRulePath)
	}

	s.mu.Lock()
	saved, err := writeRuleAtomic(filepath.Join(matchedRoot, filepath.FromSlash(matchedRel)), req.Msg.GetContent(), req.Msg.GetExpectedRevision())
	s.mu.Unlock()
	if err != nil {
		return nil, rulesErr(err)
	}
	docs, dErr := buildWorkspaceRules(agentMeta, []string{matchedRoot}, allRelFiles)
	if dErr == nil {
		for _, d := range docs {
			if fsutil.SameWorkspacePath(d.GetPath(), saved.GetPath()) {
				return connect.NewResponse(&rulesv1.SaveSessionRuleResponse{Rule: d}), nil
			}
		}
	}
	saved.AgentKind = agentMeta.id
	saved.AgentName = agentMeta.name
	saved.Name = matchedRel
	saved.WorkspaceRoot = matchedRoot
	return connect.NewResponse(&rulesv1.SaveSessionRuleResponse{Rule: saved}), nil
}
