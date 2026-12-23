package plugintools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"connectrpc.com/connect"

	commonv1 "vantaloom.dev/proto/gen/vantaloom/common/v1"
	harnessv1 "vantaloom.dev/proto/gen/vantaloom/harness/v1"
	"vantaloom.dev/proto/gen/vantaloom/harness/v1/harnessv1connect"
	"vantaloom.dev/proto/gen/vantaloom/kernel/v1/kernelv1connect"
	"vantaloom.dev/proto/gen/vantaloom/plugins/plugin_market/v1/plugin_marketv1connect"
)

const (
	pluginID    = "builtin.agent-plugins"
	findTool    = "vantaloom_find_plugins"
	installTool = "vantaloom_install_plugin"
	debugTool   = "vantaloom_debug_plugin"
)

// Tools contributes the plugin tools to the harness. No agent has anything of the kind, so every agent gets them.
type Tools struct {
	harnessv1connect.UnimplementedHarnessCapabilityServiceHandler

	gate      harnessv1connect.HarnessServiceClient
	market    plugin_marketv1connect.PluginMarketServiceClient
	plugins   kernelv1connect.KernelTransportServiceClient
	processes kernelv1connect.KernelProcessServiceClient
	clientFor func(capability string) *http.Client
	kernelURL string
	nodeID    string

	mu       sync.Mutex
	approved map[string]bool // what the user let a conversation load again and again (debug.go)
}

const findSchema = `{"type":"object","properties":{` +
	`"query":{"type":"string","description":"Words to look for in the name, id or description. Leave out to list what is installed."}` +
	`}}`

const installSchema = `{"type":"object","properties":{` +
	`"plugin_id":{"type":"string","description":"The package id, from vantaloom_find_plugins"},` +
	`"reason":{"type":"string","description":"Why you need it, in the user's language"}` +
	`},"required":["plugin_id","reason"]}`

const debugSchema = `{"type":"object","properties":{` +
	`"action":{"type":"string","enum":["load","log","call","unload"]},` +
	`"directory":{"type":"string","description":"load: absolute path of the built plugin, the folder with its plugin.json, inside this conversation's folders"},` +
	`"plugin_id":{"type":"string","description":"log, call, unload: the id in its plugin.json. For call: the plugin in the package that has the backend"},` +
	`"method":{"type":"string","description":"call: the RPC path, e.g. /acme.notes.v1.NotesService/ListNotes"},` +
	`"request":{"type":"object","description":"call: the request message as JSON"},` +
	`"lines":{"type":"integer","description":"log: how many of the last lines (default 100)"}` +
	`},"required":["action"]}`

func (t *Tools) DescribeCapabilities(context.Context, *connect.Request[harnessv1.DescribeCapabilitiesRequest]) (*connect.Response[harnessv1.DescribeCapabilitiesResponse], error) {
	// Installing and loading ask the user themselves, with what it is about (askUser); a call is not asked about twice.
	const readOnly = harnessv1.CapabilityRiskLevel_CAPABILITY_RISK_LEVEL_READ_ONLY
	return connect.NewResponse(&harnessv1.DescribeCapabilitiesResponse{
		PluginId:      pluginID,
		PluginVersion: "1.0.0",
		Tools: []*harnessv1.CapabilityToolDescriptor{{
			Name:            findTool,
			Title:           "Find Vantaloom Plugins",
			Description:     "Search Vantaloom's plugin market, or list the plugins installed here. Plugins add features and tools to Vantaloom itself.",
			InputSchemaJson: findSchema,
			RiskLevel:       readOnly,
			ReadOnly:        true,
			ParallelSafe:    true,
			OwnerPluginId:   pluginID,
			CrossAgent:      true,
		}, {
			Name:  installTool,
			Title: "Install Vantaloom Plugin",
			Description: "Ask the user to install or update a plugin from Vantaloom's market. It waits until the user decides, and what the " +
				"plugin needs is installed with it. Tools it brings are there from the user's next message.",
			InputSchemaJson: installSchema,
			RiskLevel:       readOnly,
			OwnerPluginId:   pluginID,
			CrossAgent:      true,
		}, {
			Name:  debugTool,
			Title: "Debug Vantaloom Plugin",
			Description: "Try out a Vantaloom plugin you are writing. load runs a built plugin folder in this Vantaloom (the user approves the " +
				"folder once; load again after every build), log shows what it printed, why it did not start and errors in its page, " +
				"call sends a request to its backend, unload removes it and brings back the version it replaced. " +
				"How to write one: https://github.com/Vantaloom/Vantaloom-plugins/blob/plugin-sdk/sdk/SKILL.md",
			InputSchemaJson: debugSchema,
			RiskLevel:       readOnly,
			OwnerPluginId:   pluginID,
			CrossAgent:      true,
		}},
	}), nil
}

func (t *Tools) InvokeCapabilityTool(ctx context.Context, req *connect.Request[harnessv1.InvokeCapabilityToolRequest]) (*connect.Response[harnessv1.InvokeCapabilityToolResponse], error) {
	m := req.Msg
	run, ok := map[string]func(context.Context, *harnessv1.InvokeCapabilityToolRequest) (string, error){
		findTool: t.find, installTool: t.install, debugTool: t.debug,
	}[m.GetToolName()]
	if !ok {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("unknown tool %q", m.GetToolName()))
	}
	text, err := run(ctx, m)
	if err != nil {
		text = reasonOf(err)
	}
	return connect.NewResponse(&harnessv1.InvokeCapabilityToolResponse{ContentText: text, IsError: err != nil}), nil
}

// atHome refuses a call made from a conversation on another machine: the approval card would come up here, where
// nobody sees it.
func (t *Tools) atHome(m *harnessv1.InvokeCapabilityToolRequest) error {
	if caller := strings.TrimSpace(m.GetCallerNodeId()); caller != "" && caller != "local" && caller != t.nodeID {
		return fmt.Errorf("plugins can only be installed or debugged on the machine this conversation is on")
	}
	return nil
}

// askUser puts it to the user, whatever the permission mode: a plugin stays, and runs with all of Vantaloom's access.
func (t *Tools) askUser(ctx context.Context, m *harnessv1.InvokeCapabilityToolRequest, title string, detail []string) error {
	if strings.TrimSpace(m.GetConversationId()) == "" {
		return fmt.Errorf("there is no conversation to ask the user in")
	}
	res, err := t.gate.CheckActionGrant(ctx, connect.NewRequest(&harnessv1.CheckActionGrantRequest{
		Meta:           &commonv1.CommandMeta{CommandId: m.GetToolCallId(), TargetNodeId: "local"},
		ConversationId: m.GetConversationId(),
		ScopeKey:       m.GetToolName(),
		Title:          title,
		Detail:         strings.Join(detail, "\n"),
		RiskLevel:      harnessv1.CapabilityRiskLevel_CAPABILITY_RISK_LEVEL_SYSTEM_EXEC,
		ModeId:         strings.TrimSpace(m.GetModeId()),
		UserDecides:    true,
	}))
	switch {
	case err != nil && ctx.Err() != nil:
		return fmt.Errorf("the turn was stopped before the user decided")
	case err != nil:
		return fmt.Errorf("could not ask the user: %s", reasonOf(err))
	case !res.Msg.GetAllowed():
		return fmt.Errorf("the user declined. %s", strings.TrimSpace(res.Msg.GetReason()))
	}
	return nil
}

func argsOf(m *harnessv1.InvokeCapabilityToolRequest, into any) error {
	raw := strings.TrimSpace(m.GetArgumentsJson())
	if raw == "" {
		raw = "{}"
	}
	if err := json.Unmarshal([]byte(raw), into); err != nil {
		return fmt.Errorf("invalid arguments: %w", err)
	}
	return nil
}

// reasonOf is an error without the Connect code in front.
func reasonOf(err error) string {
	var ce *connect.Error
	if errors.As(err, &ce) {
		return ce.Message()
	}
	return err.Error()
}
