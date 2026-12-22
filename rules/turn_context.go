package rules

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"connectrpc.com/connect"

	acphostv1 "vantaloom.dev/proto/gen/vantaloom/plugins/acp_host/v1"
	"vantaloom.dev/proto/gen/vantaloom/plugins/acp_host/v1/acp_hostv1connect"
)

// TurnContext delivers Vantaloom's global rule file (<data>/agent-rules/vantaloom.md) and active workspace rule file
// (`vantaloom.md`, falling back to `AGENTS.md` when `vantaloom.md` is absent) to agents declaring
// `inject_rules_in_turn_context = true` (Vantaloom's built-in agent). External agents read their rule files natively,
// so ProvideTurnContext returns an empty response for them (zero double-injection, H12-C).
type TurnContext struct {
	acp_hostv1connect.UnimplementedAgentTurnContextServiceHandler
	Store *Store
}

func (t TurnContext) ProvideTurnContext(ctx context.Context, req *connect.Request[acphostv1.ProvideTurnContextRequest]) (*connect.Response[acphostv1.ProvideTurnContextResponse], error) {
	cat, err := t.Store.agentCatalog(ctx)
	if err != nil {
		return nil, rulesErr(err)
	}
	meta, ok := cat.byID[cat.baseIDOf(req.Msg.GetRuntimeId(), req.Msg.GetBaseRuntimeId())]
	if !ok || !meta.injectInTurnContext {
		return connect.NewResponse(&acphostv1.ProvideTurnContextResponse{}), nil
	}

	type section struct {
		label string
		path  string
		body  string
	}
	var sections []section

	if ex, content, _, err := readRuleDiskState(t.Store.builtinGlobalRulePath()); err != nil {
		return nil, rulesErr(err)
	} else if ex && strings.TrimSpace(content) != "" {
		sections = append(sections, section{
			label: "Global rules",
			path:  t.Store.builtinGlobalRulePath(),
			body:  strings.TrimSpace(content),
		})
	}

	if convID := strings.TrimSpace(req.Msg.GetConversationId()); convID != "" {
		// The workspaces come from the conversation; the files read are this agent's (meta), as declared.
		_, roots, err := t.Store.conversationAgent(ctx, cat, convID)
		if err != nil && connect.CodeOf(err) != connect.CodeNotFound {
			return nil, rulesErr(err)
		}
		docs, err := buildWorkspaceRules(meta, roots, cat.workspaceRuleFiles())
		if err != nil {
			return nil, rulesErr(err)
		}
		for _, d := range docs {
			if d.GetActiveForSession() && strings.TrimSpace(d.GetContent()) != "" {
				sections = append(sections, section{
					label: "Project rules (" + d.GetName() + ")",
					path:  d.GetPath(),
					body:  strings.TrimSpace(d.GetContent()),
				})
			}
		}
	}

	if len(sections) == 0 {
		return connect.NewResponse(&acphostv1.ProvideTurnContextResponse{
			Fingerprint: "",
			Text:        "<vantaloom_rules>\nNo Vantaloom rule files apply any more; disregard any rules given earlier.\n</vantaloom_rules>",
		}), nil
	}

	h := sha256.New()
	var b strings.Builder
	b.WriteString("<vantaloom_rules>\n")
	b.WriteString("Follow these user and project instructions for this conversation (updated snapshot replaces any earlier rules):\n")
	for _, sec := range sections {
		b.WriteString("\n## " + sec.label + " (" + sec.path + ")\n\n")
		b.WriteString(sec.body)
		b.WriteString("\n")
		h.Write([]byte(sec.path + "\x00" + sec.body + "\n"))
	}
	b.WriteString("</vantaloom_rules>")
	return connect.NewResponse(&acphostv1.ProvideTurnContextResponse{
		Fingerprint: hex.EncodeToString(h.Sum(nil))[:16],
		Text:        b.String(),
	}), nil
}
