package rules

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"

	acphostv1 "vantaloom.dev/proto/gen/vantaloom/plugins/acp_host/v1"
	rulesv1 "vantaloom.dev/proto/gen/vantaloom/plugins/agent_rules/v1"
	conversationsv1 "vantaloom.dev/proto/gen/vantaloom/plugins/conversations/v1"
)

type fakeRulesHost struct {
	runtimes     []*acphostv1.AgentRuntimeDescriptor
	sources      []*acphostv1.AgentContextSources
	err          error
	runtimeCalls int
}

func (f *fakeRulesHost) ListAgentRuntimes(_ context.Context, _ *connect.Request[acphostv1.ListAgentRuntimesRequest]) (*connect.Response[acphostv1.ListAgentRuntimesResponse], error) {
	f.runtimeCalls++
	if f.err != nil {
		return nil, f.err
	}
	return connect.NewResponse(&acphostv1.ListAgentRuntimesResponse{Runtimes: f.runtimes}), nil
}

func (f *fakeRulesHost) ListAgentContextSources(_ context.Context, _ *connect.Request[acphostv1.ListAgentContextSourcesRequest]) (*connect.Response[acphostv1.ListAgentContextSourcesResponse], error) {
	if f.err != nil {
		return nil, f.err
	}
	return connect.NewResponse(&acphostv1.ListAgentContextSourcesResponse{Agents: f.sources}), nil
}

type fakeRulesConvs map[string]*conversationsv1.ConversationItem

func (m fakeRulesConvs) GetConversation(_ context.Context, req *connect.Request[conversationsv1.GetConversationRequest]) (*connect.Response[conversationsv1.GetConversationResponse], error) {
	rec, ok := m[req.Msg.GetConversationId()]
	if !ok {
		return nil, connect.NewError(connect.CodeNotFound, os.ErrNotExist)
	}
	return connect.NewResponse(&conversationsv1.GetConversationResponse{Conversation: rec}), nil
}

func TestAgentRulesSystemSessionRevisionAndTurnContext(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	claudeDir := t.TempDir()
	claudeRule := filepath.Join(claudeDir, "CLAUDE.md")
	wsDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(wsDir, "AGENTS.md"), []byte("# Fallback AGENTS\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	host := &fakeRulesHost{
		runtimes: []*acphostv1.AgentRuntimeDescriptor{
			{
				Id: "vantaloom", Name: "Vantaloom", Kind: acphostv1.AgentRuntimeKind_AGENT_RUNTIME_KIND_BUILTIN,
				SortOrder: 1, WorkspaceRuleFiles: []string{"vantaloom.md", "AGENTS.md"},
				WorkspaceRuleFirstWins: true, InjectRulesInTurnContext: true,
			},
			{
				Id: "claude-code", Name: "Claude Code", Kind: acphostv1.AgentRuntimeKind_AGENT_RUNTIME_KIND_ACP,
				SortOrder: 10, WorkspaceRuleFiles: []string{"CLAUDE.md", ".claude/CLAUDE.md"},
				InjectRulesInTurnContext: false,
			},
		},
		sources: []*acphostv1.AgentContextSources{
			{
				RuntimeId: "claude-code", DisplayName: "Claude Code", SyncEnabled: true,
				Sources: []*acphostv1.AgentContextSource{
					{Kind: "instructions", Name: "CLAUDE.md", Path: claudeRule, Scope: "user", Writable: true, Exists: false},
				},
			},
		},
	}
	convs := fakeRulesConvs{
		"c-vtl": {Id: "c-vtl", Runtime: "vantaloom--my", WorkspaceRoots: []string{wsDir}},
		"c-cc":  {Id: "c-cc", Runtime: "claude-code--my", WorkspaceRoots: []string{wsDir}},
	}

	store, err := NewStore(dataDir, host, convs)
	if err != nil {
		t.Fatal(err)
	}

	// 1. System rules: creates & writes back ~/.claude/CLAUDE.md in place, enforces revision conflicts, rejects unlisted paths!
	sysRes, err := store.ListSystemRules(ctx, connect.NewRequest(&rulesv1.ListSystemRulesRequest{}))
	if err != nil || len(sysRes.Msg.GetRules()) != 2 {
		t.Fatalf("system rules = %v, %v", sysRes, err)
	}
	saveCC, err := store.SaveSystemRule(ctx, connect.NewRequest(&rulesv1.SaveSystemRuleRequest{
		AgentKind: "claude-code", Path: claudeRule, Content: "# Claude Global\r\nBe concise.", ExpectedRevision: "",
	}))
	if err != nil || !saveCC.Msg.GetRule().GetExists() {
		t.Fatalf("SaveSystemRule failed: %v", err)
	}
	if diskRaw, err := os.ReadFile(claudeRule); err != nil || string(diskRaw) != "# Claude Global\nBe concise." {
		t.Fatalf("written CLAUDE.md = %q, %v", diskRaw, err)
	}
	// Stale revision must fail with FailedPrecondition!
	if _, err := store.SaveSystemRule(ctx, connect.NewRequest(&rulesv1.SaveSystemRuleRequest{
		AgentKind: "claude-code", Path: claudeRule, Content: "overwrite", ExpectedRevision: "stale",
	})); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("expected FailedPrecondition on stale revision, got %v", err)
	}
	// Arbitrary path outside registered slots must fail with PermissionDenied!
	if _, err := store.SaveSystemRule(ctx, connect.NewRequest(&rulesv1.SaveSystemRuleRequest{
		AgentKind: "claude-code", Path: filepath.Join(claudeDir, "evil.md"), Content: "bad",
	})); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("expected PermissionDenied on unregistered path, got %v", err)
	}

	// 2. Session rules + TurnContext priority: Vantaloom reads AGENTS.md when vantaloom.md is absent, and switches to vantaloom.md once created!
	tc := TurnContext{Store: store}
	tcFallback, err := tc.ProvideTurnContext(ctx, connect.NewRequest(&acphostv1.ProvideTurnContextRequest{
		ConversationId: "c-vtl", BaseRuntimeId: "vantaloom",
	}))
	if err != nil || !strings.Contains(tcFallback.Msg.GetText(), "# Fallback AGENTS") {
		t.Fatalf("expected AGENTS.md fallback in turn context: %+v, %v", tcFallback, err)
	}

	// Save vantaloom.md via SaveSessionRule -> now vantaloom.md wins over AGENTS.md!
	vtlWsRule := filepath.Join(wsDir, "vantaloom.md")
	saveWs, err := store.SaveSessionRule(ctx, connect.NewRequest(&rulesv1.SaveSessionRuleRequest{
		ConversationId: "c-vtl", Path: vtlWsRule, Content: "# Primary Vantaloom Rule", ExpectedRevision: "",
	}))
	if err != nil || !saveWs.Msg.GetRule().GetActiveForSession() {
		t.Fatalf("SaveSessionRule vantaloom.md: %+v, %v", saveWs, err)
	}
	sessRes, err := store.ListSessionRules(ctx, connect.NewRequest(&rulesv1.ListSessionRulesRequest{ConversationId: "c-vtl"}))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range sessRes.Msg.GetRules() {
		if r.GetName() == "vantaloom.md" && !r.GetActiveForSession() {
			t.Fatalf("vantaloom.md should be active: %+v", r)
		}
		if r.GetName() == "AGENTS.md" && r.GetActiveForSession() {
			t.Fatalf("AGENTS.md should no longer be active once vantaloom.md exists: %+v", r)
		}
	}
	tcPrimary, err := tc.ProvideTurnContext(ctx, connect.NewRequest(&acphostv1.ProvideTurnContextRequest{
		ConversationId: "c-vtl", BaseRuntimeId: "vantaloom",
	}))
	if err != nil || !strings.Contains(tcPrimary.Msg.GetText(), "# Primary Vantaloom Rule") || strings.Contains(tcPrimary.Msg.GetText(), "# Fallback AGENTS") {
		t.Fatalf("vantaloom.md must supersede AGENTS.md in turn context: %s", tcPrimary.Msg.GetText())
	}

	// 3. External agents (claude-code) receive NO turn-context injection (they read their files natively).
	tcCC, err := tc.ProvideTurnContext(ctx, connect.NewRequest(&acphostv1.ProvideTurnContextRequest{
		ConversationId: "c-cc", BaseRuntimeId: "claude-code",
	}))
	if err != nil || tcCC.Msg.GetFingerprint() != "" || tcCC.Msg.GetText() != "" {
		t.Fatalf("external agent must not receive turn-context rule injection: %+v, %v", tcCC, err)
	}
}

// R3 / R4: acp-host failing is an error (not a list with only Vantaloom in it); acp-host switched off is not; a turn
// asks acp-host for the agents once.
func TestRulesHostFailuresAndOneAgentReadPerTurn(t *testing.T) {
	ctx := context.Background()
	wsDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(wsDir, "vantaloom.md"), []byte("# Project rules\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	host := &fakeRulesHost{runtimes: []*acphostv1.AgentRuntimeDescriptor{{
		Id: "vantaloom", Name: "Vantaloom", Kind: acphostv1.AgentRuntimeKind_AGENT_RUNTIME_KIND_BUILTIN,
		WorkspaceRuleFiles: []string{"vantaloom.md", "AGENTS.md"}, WorkspaceRuleFirstWins: true, InjectRulesInTurnContext: true,
	}}}
	convs := fakeRulesConvs{"c1": {Id: "c1", Runtime: "vantaloom", WorkspaceRoots: []string{wsDir}}}
	store, err := NewStore(t.TempDir(), host, convs)
	if err != nil {
		t.Fatal(err)
	}

	res, err := (TurnContext{Store: store}).ProvideTurnContext(ctx, connect.NewRequest(&acphostv1.ProvideTurnContextRequest{
		ConversationId: "c1", RuntimeId: "vantaloom",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Msg.GetText(), "# Project rules") {
		t.Fatalf("project rules missing from the turn context:\n%s", res.Msg.GetText())
	}
	if host.runtimeCalls != 1 {
		t.Fatalf("one turn asked acp-host for the agents %d times, want 1", host.runtimeCalls)
	}

	host.err = connect.NewError(connect.CodeInternal, errors.New("acp-host broke"))
	if _, err := store.ListSystemRules(ctx, connect.NewRequest(&rulesv1.ListSystemRulesRequest{})); err == nil {
		t.Fatal("a failing acp-host must fail the list, not show Vantaloom's rules alone")
	}
	if _, err := (TurnContext{Store: store}).ProvideTurnContext(ctx, connect.NewRequest(&acphostv1.ProvideTurnContextRequest{
		ConversationId: "c1", RuntimeId: "vantaloom",
	})); err == nil {
		t.Fatal("a failing acp-host must fail the turn context")
	}

	host.err = connect.NewError(connect.CodeUnavailable, errors.New("capability provider unavailable: acp-host"))
	list, err := store.ListSystemRules(ctx, connect.NewRequest(&rulesv1.ListSystemRulesRequest{}))
	if err != nil {
		t.Fatalf("acp-host switched off: want Vantaloom's own rule file, got %v", err)
	}
	if len(list.Msg.GetRules()) != 1 || list.Msg.GetRules()[0].GetAgentKind() != "vantaloom" {
		t.Fatalf("acp-host switched off: want Vantaloom's rule file only, got %+v", list.Msg.GetRules())
	}
}
