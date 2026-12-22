// Package service implements builtin.agent-rules (H12): the agents' instruction files — each external agent's
// user-level file and Vantaloom's own global rules (system_rules.go), the workspace files a conversation's agent reads
// (workspace_rules.go), and the turn context that hands Vantaloom's own agent its rules (turn_context.go). Which agents
// exist and which files they read comes from acp-host (agent_catalog.go); files are read and written in place
// (rule_file.go).
package rules

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"connectrpc.com/connect"

	acphostv1 "vantaloom.dev/proto/gen/vantaloom/plugins/acp_host/v1"
	"vantaloom.dev/proto/gen/vantaloom/plugins/acp_host/v1/acp_hostv1connect"
	"vantaloom.dev/proto/gen/vantaloom/plugins/agent_rules/v1/agent_rulesv1connect"
	conversationsv1 "vantaloom.dev/proto/gen/vantaloom/plugins/conversations/v1"
	"vantaloom.dev/proto/gen/vantaloom/plugins/conversations/v1/conversationsv1connect"
)

const (
	builtinRuleFileName = "vantaloom.md"
	maxRuleFileBytes    = 1 << 20 // 1 MiB safety cap per rule file
)

var (
	errNeedConv        = errors.New("会话级规则要给会话 id")
	errBadRulePath     = errors.New("不能读写未登记为规则文档的文件路径")
	errRevisionChanged = errors.New("规则文件已被外部修改，请重新加载后再保存")
	errRuleTooLarge    = fmt.Errorf("规则文件不能超过 %d KB", maxRuleFileBytes>>10)
)

// HostClient is the subset of AcpHostService used to discover agents and their declarative rule locations.
type HostClient interface {
	ListAgentRuntimes(context.Context, *connect.Request[acphostv1.ListAgentRuntimesRequest]) (*connect.Response[acphostv1.ListAgentRuntimesResponse], error)
	ListAgentContextSources(context.Context, *connect.Request[acphostv1.ListAgentContextSourcesRequest]) (*connect.Response[acphostv1.ListAgentContextSourcesResponse], error)
}

// ConversationClient is the subset of ConversationService used to read a conversation's workspaces and agent.
type ConversationClient interface {
	GetConversation(context.Context, *connect.Request[conversationsv1.GetConversationRequest]) (*connect.Response[conversationsv1.GetConversationResponse], error)
}

var (
	_ HostClient         = (acp_hostv1connect.AcpHostServiceClient)(nil)
	_ ConversationClient = (conversationsv1connect.ConversationsServiceClient)(nil)
)

// Store implements AgentRulesService.
type Store struct {
	agent_rulesv1connect.UnimplementedAgentRulesServiceHandler

	root  string // <data>/agent-rules
	host  HostClient
	convs ConversationClient

	mu sync.Mutex
}

func NewStore(dataDir string, host HostClient, convs ConversationClient) (*Store, error) {
	root := filepath.Join(dataDir, "agent-rules")
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, err
	}
	return &Store{root: root, host: host, convs: convs}, nil
}

func (s *Store) builtinGlobalRulePath() string {
	return filepath.Join(s.root, builtinRuleFileName)
}

func rulesErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, errNeedConv), errors.Is(err, errRuleTooLarge):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, errBadRulePath):
		return connect.NewError(connect.CodePermissionDenied, err)
	case errors.Is(err, errRevisionChanged):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	default:
		var ce *connect.Error
		if errors.As(err, &ce) {
			return err
		}
		return connect.NewError(connect.CodeInternal, err)
	}
}
