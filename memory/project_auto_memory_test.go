package memory

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"

	acphostv1 "vantaloom.dev/proto/gen/vantaloom/plugins/acp_host/v1"
	memoryv1 "vantaloom.dev/proto/gen/vantaloom/plugins/agent_memory/v1"
	conversationsv1 "vantaloom.dev/proto/gen/vantaloom/plugins/conversations/v1"
)

type fakeAutoMemConvs map[string]*conversationsv1.ConversationItem

func (m fakeAutoMemConvs) GetConversation(_ context.Context, req *connect.Request[conversationsv1.GetConversationRequest]) (*connect.Response[conversationsv1.GetConversationResponse], error) {
	rec, ok := m[req.Msg.GetConversationId()]
	if !ok {
		return nil, connect.NewError(connect.CodeNotFound, os.ErrNotExist)
	}
	return connect.NewResponse(&conversationsv1.GetConversationResponse{Conversation: rec}), nil
}

type fakeAutoMemHost struct {
	runtimes []*acphostv1.AgentRuntimeDescriptor
	sources  []*acphostv1.AgentContextSources
}

func (f *fakeAutoMemHost) ListAgentRuntimes(_ context.Context, _ *connect.Request[acphostv1.ListAgentRuntimesRequest]) (*connect.Response[acphostv1.ListAgentRuntimesResponse], error) {
	return connect.NewResponse(&acphostv1.ListAgentRuntimesResponse{Runtimes: f.runtimes}), nil
}

func (f *fakeAutoMemHost) ListAgentContextSources(_ context.Context, _ *connect.Request[acphostv1.ListAgentContextSourcesRequest]) (*connect.Response[acphostv1.ListAgentContextSourcesResponse], error) {
	return connect.NewResponse(&acphostv1.ListAgentContextSourcesResponse{Agents: f.sources}), nil
}

func TestListProjectAutoMemoriesReadsWithoutMutatingExternalDir(t *testing.T) {
	ctx := context.Background()
	memDir := filepath.Join(t.TempDir(), "memory")
	if err := os.MkdirAll(memDir, 0o700); err != nil {
		t.Fatal(err)
	}
	// Plain free-text MEMORY.md + a structured entry file: must NOT trigger adoptLegacyIndex or write anything!
	if err := os.WriteFile(filepath.Join(memDir, "MEMORY.md"), []byte("# Claude Auto Notes\n- [style](style.md) — gofmt\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(memDir, "style.md"), []byte("---\nname: style\ndescription: gofmt\ntype: feedback\n---\nAlways run gofmt.\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	convs := fakeAutoMemConvs{
		"c1": {Id: "c1", Runtime: "claude-code--mine", WorkspaceRoots: []string{`D:\Projects\Demo`}},
	}
	host := &fakeAutoMemHost{
		runtimes: []*acphostv1.AgentRuntimeDescriptor{
			{Id: "claude-code--mine", BaseRuntimeId: "claude-code", IsDerivedProfile: true},
		},
		sources: []*acphostv1.AgentContextSources{
			{
				RuntimeId: "claude-code",
				Sources: []*acphostv1.AgentContextSource{
					{Kind: "memory", Scope: "project-auto", Name: `D:\Projects\Demo`, Path: memDir},
				},
			},
		},
	}
	store, err := NewStoreWithContext(t.TempDir(), nil, convs, host)
	if err != nil {
		t.Fatal(err)
	}
	res, err := store.ListProjectAutoMemories(ctx, connect.NewRequest(&memoryv1.ListProjectAutoMemoriesRequest{ConversationId: "c1"}))
	if err != nil {
		t.Fatal(err)
	}
	if !res.Msg.GetApplicable() || len(res.Msg.GetGroups()) != 1 {
		t.Fatalf("groups = %+v", res.Msg)
	}
	g := res.Msg.GetGroups()[0]
	if !strings.Contains(g.GetIndexMarkdown(), "# Claude Auto Notes") || len(g.GetEntries()) != 1 || g.GetEntries()[0].GetName() != "style" {
		t.Fatalf("group = %+v", g)
	}
	if _, err := os.Stat(filepath.Join(memDir, "earlier_notes.md")); !os.IsNotExist(err) {
		t.Fatalf("external project auto-memory directory must never be mutated")
	}
}
