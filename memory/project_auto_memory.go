package memory

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"connectrpc.com/connect"

	commonv1 "vantaloom.dev/proto/gen/vantaloom/common/v1"
	acphostv1 "vantaloom.dev/proto/gen/vantaloom/plugins/acp_host/v1"
	"vantaloom.dev/proto/gen/vantaloom/plugins/acp_host/v1/acp_hostv1connect"
	memoryv1 "vantaloom.dev/proto/gen/vantaloom/plugins/agent_memory/v1"
	conversationsv1 "vantaloom.dev/proto/gen/vantaloom/plugins/conversations/v1"
	"vantaloom.dev/proto/gen/vantaloom/plugins/conversations/v1/conversationsv1connect"
	"vantaloom.dev/sdk/go/acp/adapterkit"
)

// ConversationReader is the subset of ConversationService used to look up a conversation's workspaces and agent.
type ConversationReader interface {
	GetConversation(context.Context, *connect.Request[conversationsv1.GetConversationRequest]) (*connect.Response[conversationsv1.GetConversationResponse], error)
}

// HostContextReader is the subset of AcpHostService used to discover project-scoped auto-memory directories declared by
// the conversation's ACP adapter (H12, zero vendor IDs in agent-memory).
type HostContextReader interface {
	ListAgentRuntimes(context.Context, *connect.Request[acphostv1.ListAgentRuntimesRequest]) (*connect.Response[acphostv1.ListAgentRuntimesResponse], error)
	ListAgentContextSources(context.Context, *connect.Request[acphostv1.ListAgentContextSourcesRequest]) (*connect.Response[acphostv1.ListAgentContextSourcesResponse], error)
}

var (
	_ ConversationReader = (conversationsv1connect.ConversationsServiceClient)(nil)
	_ HostContextReader  = (acp_hostv1connect.AcpHostServiceClient)(nil)
)

// ListProjectAutoMemories reads any project-scoped auto-memory folders declared by this conversation's
// ACP adapter and workspace folders. Strictly read-only: never modifies files inside the external agent's directory.
func (s *Store) ListProjectAutoMemories(ctx context.Context, req *connect.Request[memoryv1.ListProjectAutoMemoriesRequest]) (*connect.Response[memoryv1.ListProjectAutoMemoriesResponse], error) {
	convID := strings.TrimSpace(req.Msg.GetConversationId())
	if convID == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errNeedConv)
	}
	if s.convs == nil || s.host == nil {
		return connect.NewResponse(&memoryv1.ListProjectAutoMemoriesResponse{}), nil
	}

	cCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	convRes, err := s.convs.GetConversation(cCtx, connect.NewRequest(&conversationsv1.GetConversationRequest{
		Target:         &commonv1.NodeTarget{NodeId: "local"},
		ConversationId: convID,
	}))
	cancel()
	if err != nil {
		if connect.CodeOf(err) == connect.CodeNotFound {
			return connect.NewResponse(&memoryv1.ListProjectAutoMemoriesResponse{}), nil
		}
		return nil, err
	}
	conv := convRes.Msg.GetConversation()
	roots := conv.GetWorkspaceRoots()
	rtID := strings.TrimSpace(conv.GetRuntime())
	explicitBase := ""

	rCtx, rCancel := context.WithTimeout(ctx, 4*time.Second)
	rtsRes, rErr := s.host.ListAgentRuntimes(rCtx, connect.NewRequest(&acphostv1.ListAgentRuntimesRequest{
		Target: &commonv1.NodeTarget{NodeId: "local"},
	}))
	rCancel()
	if rErr == nil {
		for _, rt := range rtsRes.Msg.GetRuntimes() {
			if rt.GetId() == rtID && strings.TrimSpace(rt.GetBaseRuntimeId()) != "" {
				explicitBase = strings.TrimSpace(rt.GetBaseRuntimeId())
				break
			}
		}
	}
	baseRtID := adapterkit.ResolveBaseRuntimeID(rtID, explicitBase)

	if len(roots) == 0 {
		return connect.NewResponse(&memoryv1.ListProjectAutoMemoriesResponse{}), nil
	}

	sCtx, sCancel := context.WithTimeout(ctx, 5*time.Second)
	srcRes, err := s.host.ListAgentContextSources(sCtx, connect.NewRequest(&acphostv1.ListAgentContextSourcesRequest{
		Meta:           &commonv1.CommandMeta{TargetNodeId: "local"},
		WorkspaceRoots: roots,
	}))
	sCancel()
	if err != nil {
		return connect.NewResponse(&memoryv1.ListProjectAutoMemoriesResponse{}), nil
	}

	out := &memoryv1.ListProjectAutoMemoriesResponse{}
	for _, agent := range srcRes.Msg.GetAgents() {
		if agent.GetRuntimeId() != baseRtID {
			continue
		}
		for _, src := range agent.GetSources() {
			if src.GetKind() != "memory" || src.GetScope() != "project-auto" {
				continue
			}
			out.Applicable = true
			memDir := strings.TrimSpace(src.GetPath())
			if memDir == "" {
				continue
			}
			grp := &memoryv1.ProjectAutoMemoryGroup{
				WorkspaceRoot: src.GetName(),
				MemoryDir:     memDir,
				Source:        agent.GetRuntimeId(),
			}
			if rawIdx, iErr := os.ReadFile(filepath.Join(memDir, indexFileName)); iErr == nil {
				grp.IndexMarkdown = strings.ReplaceAll(string(rawIdx), "\r\n", "\n")
			}
			if dirEntries, dErr := os.ReadDir(memDir); dErr == nil {
				for _, de := range dirEntries {
					if de.IsDir() || !strings.EqualFold(filepath.Ext(de.Name()), ".md") || strings.EqualFold(de.Name(), indexFileName) {
						continue
					}
					if entry, eErr := readEntryReadOnly(filepath.Join(memDir, de.Name())); eErr == nil {
						grp.Entries = append(grp.Entries, entry)
					}
				}
				sortEntries(grp.Entries)
			}
			out.Groups = append(out.Groups, grp)
		}
	}
	return connect.NewResponse(out), nil
}

func readEntryReadOnly(path string) (*memoryv1.MemoryEntry, error) {
	entry, err := readEntry(path)
	if err == nil {
		return entry, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	raw, rErr := os.ReadFile(path)
	if rErr != nil {
		return nil, rErr
	}
	st, _ := os.Stat(path)
	var modMs int64
	if st != nil {
		modMs = st.ModTime().UnixMilli()
	}
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	return &memoryv1.MemoryEntry{
		File:            filepath.Base(path),
		Name:            base,
		Content:         strings.TrimSpace(strings.ReplaceAll(string(raw), "\r\n", "\n")),
		Path:            path,
		UpdatedAtUnixMs: modMs,
	}, nil
}
