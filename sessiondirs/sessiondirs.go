// Package sessiondirs finds the folder of a conversation.
package sessiondirs

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"connectrpc.com/connect"

	sessionfilesv1 "vantaloom.dev/proto/gen/vantaloom/plugins/session_files/v1"
	"vantaloom.dev/proto/gen/vantaloom/plugins/session_files/v1/session_filesv1connect"
	"vantaloom.dev/sdk/go/plugin"
)

// Resolver resolves a conversation's capabilities/ folder: its own skills are in capabilities/skills, its memory in
// capabilities/memory, its MCP servers in capabilities/mcp-servers.json.
type Resolver interface {
	CapabilitiesDir(ctx context.Context, conversationID string) (string, error)
}

// SessionFiles asks builtin.session-files (it creates the folder skeleton on first use).
type SessionFiles struct {
	Client session_filesv1connect.SessionFilesServiceClient
}

// FromKernel asks through the kernel the plugin runs under.
func FromKernel(env plugin.RuntimeEnv) SessionFiles {
	return SessionFiles{Client: session_filesv1connect.NewSessionFilesServiceClient(env.CapabilityClient("session.files"), env.KernelURL)}
}

func (d SessionFiles) CapabilitiesDir(ctx context.Context, conversationID string) (string, error) {
	res, err := d.Client.ResolveSession(ctx, connect.NewRequest(&sessionfilesv1.ResolveSessionRequest{ConversationId: conversationID}))
	if err != nil {
		return "", fmt.Errorf("resolve session folder of %s: %w", conversationID, err)
	}
	dir := strings.TrimSpace(res.Msg.GetPaths().GetCapabilities())
	if dir == "" {
		return "", errors.New("session-files returned no capabilities folder")
	}
	return dir, nil
}
