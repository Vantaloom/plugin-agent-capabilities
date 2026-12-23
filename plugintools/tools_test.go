package plugintools

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	harnessv1 "vantaloom.dev/proto/gen/vantaloom/harness/v1"
	"vantaloom.dev/proto/gen/vantaloom/harness/v1/harnessv1connect"
	kernelv1 "vantaloom.dev/proto/gen/vantaloom/kernel/v1"
	"vantaloom.dev/proto/gen/vantaloom/kernel/v1/kernelv1connect"
	pmv1 "vantaloom.dev/proto/gen/vantaloom/plugins/plugin_market/v1"
	"vantaloom.dev/proto/gen/vantaloom/plugins/plugin_market/v1/plugin_marketv1connect"
	"vantaloom.dev/sdk/go/plugin"
	"vantaloom.dev/sdk/go/transport"
)

// fakeKernel stands for everything the tools talk to: the approval gate, the market, the plugin list, the logs, and the
// plugin being debugged.
type fakeKernel struct {
	harnessv1connect.UnimplementedHarnessServiceHandler
	plugin_marketv1connect.UnimplementedPluginMarketServiceHandler
	kernelv1connect.UnimplementedKernelTransportServiceHandler
	kernelv1connect.UnimplementedKernelProcessServiceHandler

	allow bool
	asked []*harnessv1.CheckActionGrantRequest

	snap     *pmv1.MarketSnapshot
	also     []*pmv1.PlannedChange
	loadErr  error
	changes  []string // what was done in the market
	plugins  []*kernelv1.PluginStateSummary
	logs     map[string][]*kernelv1.PluginLogLine
	gotCalls []string // capability, path and body of calls to plugins
}

func (k *fakeKernel) CheckActionGrant(_ context.Context, req *connect.Request[harnessv1.CheckActionGrantRequest]) (*connect.Response[harnessv1.CheckActionGrantResponse], error) {
	k.asked = append(k.asked, req.Msg)
	return connect.NewResponse(&harnessv1.CheckActionGrantResponse{Allowed: k.allow, Reason: "现在不需要"}), nil
}

func (k *fakeKernel) GetMarketSnapshot(context.Context, *connect.Request[pmv1.GetMarketSnapshotRequest]) (*connect.Response[pmv1.GetMarketSnapshotResponse], error) {
	return connect.NewResponse(&pmv1.GetMarketSnapshotResponse{Snapshot: k.snap}), nil
}

func (k *fakeKernel) InstallMarketPlugin(_ context.Context, req *connect.Request[pmv1.InstallMarketPluginRequest]) (*connect.Response[pmv1.InstallMarketPluginResponse], error) {
	m := req.Msg
	if m.GetAskFirst() && len(k.also) > 0 {
		return connect.NewResponse(&pmv1.InstallMarketPluginResponse{Also: k.also}), nil
	}
	if k.loadErr != nil {
		return nil, k.loadErr
	}
	k.changes = append(k.changes, "install "+m.GetPluginId()+m.GetDevelopmentDirectory())
	if dir := m.GetDevelopmentDirectory(); dir != "" {
		k.snap.Installed = append(k.snap.Installed, &pmv1.InstalledMarketPluginItem{Id: m.GetPluginId(), Name: "记事", Version: "vtl-dev-1", Enabled: true, DevelopmentDirectory: dir})
	}
	return connect.NewResponse(&pmv1.InstallMarketPluginResponse{Ok: true, Installed: &pmv1.InstalledMarketPluginItem{Id: m.GetPluginId(), Version: "2.0.0"}}), nil
}

func (k *fakeKernel) UpdateMarketPlugin(_ context.Context, req *connect.Request[pmv1.UpdateMarketPluginRequest]) (*connect.Response[pmv1.UpdateMarketPluginResponse], error) {
	k.changes = append(k.changes, "update "+req.Msg.GetPluginId())
	return connect.NewResponse(&pmv1.UpdateMarketPluginResponse{Ok: true, Updated: &pmv1.InstalledMarketPluginItem{Version: "2.0.0"}}), nil
}

func (k *fakeKernel) UninstallMarketPlugin(_ context.Context, req *connect.Request[pmv1.UninstallMarketPluginRequest]) (*connect.Response[pmv1.UninstallMarketPluginResponse], error) {
	k.changes = append(k.changes, "uninstall "+req.Msg.GetPluginId())
	return connect.NewResponse(&pmv1.UninstallMarketPluginResponse{Ok: true}), nil
}

func (k *fakeKernel) RollbackMarketPlugin(_ context.Context, req *connect.Request[pmv1.RollbackMarketPluginRequest]) (*connect.Response[pmv1.RollbackMarketPluginResponse], error) {
	k.changes = append(k.changes, "restore "+req.Msg.GetPluginId()+" "+req.Msg.GetTargetVersion())
	return connect.NewResponse(&pmv1.RollbackMarketPluginResponse{Ok: true}), nil
}

func (k *fakeKernel) ListPlugins(context.Context, *connect.Request[kernelv1.ListPluginsRequest]) (*connect.Response[kernelv1.ListPluginsResponse], error) {
	return connect.NewResponse(&kernelv1.ListPluginsResponse{Plugins: k.plugins}), nil
}

func (k *fakeKernel) GetPluginLog(_ context.Context, req *connect.Request[kernelv1.GetPluginLogRequest]) (*connect.Response[kernelv1.GetPluginLogResponse], error) {
	lines, ok := k.logs[req.Msg.GetPluginId()]
	if !ok {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("not in development"))
	}
	return connect.NewResponse(&kernelv1.GetPluginLogResponse{Lines: lines}), nil
}

func start(t *testing.T, k *fakeKernel) *Tools {
	t.Helper()
	backend := http.NewServeMux()
	backend.Handle(harnessv1connect.NewHarnessServiceHandler(k))
	backend.Handle(plugin_marketv1connect.NewPluginMarketServiceHandler(k))
	backend.Handle(kernelv1connect.NewKernelTransportServiceHandler(k))
	backend.Handle(kernelv1connect.NewKernelProcessServiceHandler(k))
	backend.HandleFunc("/acme.notes.v1.NotesService/", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		k.gotCalls = append(k.gotCalls, r.Header.Get(transport.CapabilityHeader)+" "+r.URL.Path+" "+string(body))
		if strings.HasSuffix(r.URL.Path, "/Break") {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, `{"code":"internal","message":"boom"}`)
			return
		}
		_, _ = io.WriteString(w, `{"notes":["a"]}`)
	})
	kernel := httptest.NewServer(backend)
	t.Cleanup(kernel.Close)
	env := plugin.RuntimeEnv{KernelURL: kernel.URL, PluginID: pluginID, InternalToken: "t", BaseClient: kernel.Client()}
	return newTools(env)
}

func (k *fakeKernel) run(t *testing.T, tools *Tools, tool string, args map[string]any, roots ...string) (string, bool) {
	t.Helper()
	raw, _ := json.Marshal(args)
	res, err := tools.InvokeCapabilityTool(t.Context(), connect.NewRequest(&harnessv1.InvokeCapabilityToolRequest{
		ToolName: tool, ArgumentsJson: string(raw), ConversationId: "c1", ModeId: "unrestricted", WorkspaceRoots: roots,
	}))
	if err != nil {
		t.Fatal(err)
	}
	return res.Msg.GetContentText(), res.Msg.GetIsError()
}

func market() *fakeKernel {
	return &fakeKernel{allow: true, snap: &pmv1.MarketSnapshot{
		Catalog: []*pmv1.MarketPluginItem{
			{Id: "acme.search", Name: "网页搜索", Version: "2.0.0", Publisher: "Acme", Summary: "搜网页", SignatureVerified: true, Installs: 3,
				Requires: []*pmv1.PluginRequirement{{Id: "acme.base", PackageId: "acme.base", Name: "基础件", State: "install"}, {Id: "x", Name: "已装的", State: "ok"}}},
			{Id: "acme.old", Name: "旧的", Version: "2.0.0", SignatureVerified: true, Installs: 9, Summary: "也能搜索网页"},
			{Id: "acme.unsigned", Name: "没签名的", Version: "1.0.0"},
		},
		Installed: []*pmv1.InstalledMarketPluginItem{{Id: "acme.old", Name: "旧的", Version: "1.0.0", Enabled: false}},
	}}
}

func TestFind(t *testing.T) {
	k := market()
	tools := start(t, k)
	out, isErr := k.run(t, tools, findTool, map[string]any{"query": "搜 网页"})
	if isErr || strings.Index(out, "acme.old 2.0.0") > strings.Index(out, "acme.search 2.0.0") ||
		!strings.Contains(out, "[not installed]") || !strings.Contains(out, "[installed 1.0.0] (turned off)") || strings.Contains(out, "unsigned") {
		t.Fatalf("%v\n%s", isErr, out)
	}
	if out, _ := k.run(t, tools, findTool, nil); !strings.Contains(out, "acme.old 1.0.0") || strings.Contains(out, "acme.search") {
		t.Fatalf("installed list:\n%s", out)
	}
}

func TestInstallAsksTheUserInEveryMode(t *testing.T) {
	k := market()
	k.allow = false
	tools := start(t, k)
	args := map[string]any{"plugin_id": "acme.search", "reason": "要查资料"}
	out, isErr := k.run(t, tools, installTool, args)
	if !isErr || !strings.Contains(out, "现在不需要") || len(k.changes) > 0 {
		t.Fatalf("declined, yet: %q %v", out, k.changes)
	}
	ask := k.asked[0]
	if !ask.GetUserDecides() || ask.GetTitle() != "安装插件「网页搜索」" || !strings.Contains(ask.GetDetail(), "一起安装或更新：基础件") || !strings.Contains(ask.GetDetail(), "要查资料") {
		t.Fatalf("card: %v", ask)
	}

	// Agreed: what the card named goes along without another question; what it did not name is asked about.
	k.allow, k.asked = true, nil
	k.also = []*pmv1.PlannedChange{{PluginId: "acme.base", Name: "基础件", Action: "install"}}
	if out, isErr := k.run(t, tools, installTool, args); isErr || len(k.asked) != 1 || !slices.Equal(k.changes, []string{"install acme.search"}) {
		t.Fatalf("%q asked=%d %v", out, len(k.asked), k.changes)
	}
	k.asked = nil
	k.also = append(k.also, &pmv1.PlannedChange{PluginId: "acme.deep", Name: "更底下的", Action: "install"})
	if _, isErr := k.run(t, tools, installTool, args); isErr || len(k.asked) != 2 || !strings.Contains(k.asked[1].GetDetail(), "更底下的") {
		t.Fatalf("asked %d times: %v", len(k.asked), k.asked)
	}
}

func TestInstallUpdatesAndRefuses(t *testing.T) {
	k := market()
	tools := start(t, k)
	if out, isErr := k.run(t, tools, installTool, map[string]any{"plugin_id": "acme.old"}); isErr || !slices.Equal(k.changes, []string{"update acme.old"}) || !strings.Contains(k.asked[0].GetDetail(), "1.0.0 → 2.0.0") {
		t.Fatalf("%q %v", out, k.changes)
	}
	k.asked = nil
	for id, want := range map[string]string{"acme.unsigned": "not signed", "acme.none": "no plugin"} {
		if out, isErr := k.run(t, tools, installTool, map[string]any{"plugin_id": id}); !isErr || !strings.Contains(out, want) {
			t.Fatalf("%s: %q", id, out)
		}
	}
	res, err := tools.InvokeCapabilityTool(t.Context(), connect.NewRequest(&harnessv1.InvokeCapabilityToolRequest{
		ToolName: installTool, ArgumentsJson: `{"plugin_id":"acme.search"}`, ConversationId: "c1", CallerNodeId: "another-machine",
	}))
	if err != nil || !res.Msg.GetIsError() || len(k.asked) > 0 {
		t.Fatalf("a conversation on another machine: %v %v", res, err)
	}
}

func pluginDir(t *testing.T, manifest string) (root, dir string) {
	t.Helper()
	root = t.TempDir()
	dir = filepath.Join(root, "notes", "dist")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	return root, dir
}

func TestDebugRound(t *testing.T) {
	k := market()
	k.plugins = []*kernelv1.PluginStateSummary{
		{PluginId: "acme.notes", Enabled: true, Provides: []string{"shared", "notes"}, RuntimeState: kernelv1.PluginRuntimeState_PLUGIN_RUNTIME_STATE_SLEEPING},
		{PluginId: "other", Enabled: true, Provides: []string{"shared"}},
	}
	now := time.Now()
	k.logs = map[string][]*kernelv1.PluginLogLine{"acme.notes": {
		{AtUnixMs: now.Add(-time.Hour).UnixMilli(), Text: "from an earlier build"},
		{AtUnixMs: now.Add(time.Hour).UnixMilli(), Source: kernelv1.PluginLogSource_PLUGIN_LOG_SOURCE_PAGE, Text: "x is not defined"},
	}}
	tools := start(t, k)
	root, dir := pluginDir(t, `{"id":"acme.notes","name":"记事"}`)
	load := map[string]any{"action": "load", "directory": dir}

	out, isErr := k.run(t, tools, debugTool, load, root)
	if isErr || !strings.Contains(out, "backend starts with the first call") || !strings.Contains(out, "[page] x is not defined") || strings.Contains(out, "earlier build") {
		t.Fatalf("%v\n%s", isErr, out)
	}
	if !k.asked[0].GetUserDecides() || !strings.Contains(k.asked[0].GetDetail(), dir) {
		t.Fatalf("card: %v", k.asked[0])
	}
	if _, isErr := k.run(t, tools, debugTool, load, root); isErr || len(k.asked) != 1 {
		t.Fatalf("the same folder again: asked %d times", len(k.asked))
	}

	out, isErr = k.run(t, tools, debugTool, map[string]any{"action": "call", "plugin_id": "acme.notes", "method": "/acme.notes.v1.NotesService/List", "request": map[string]any{"q": "a"}}, root)
	if isErr || !strings.Contains(out, `{"notes":["a"]}`) || !slices.Equal(k.gotCalls, []string{`notes /acme.notes.v1.NotesService/List {"q":"a"}`}) {
		t.Fatalf("%v %q %v", isErr, out, k.gotCalls)
	}
	if out, isErr = k.run(t, tools, debugTool, map[string]any{"action": "call", "plugin_id": "acme.notes", "method": "/acme.notes.v1.NotesService/Break"}, root); !isErr || !strings.Contains(out, "boom") {
		t.Fatalf("%v %q", isErr, out)
	}
	if out, _ = k.run(t, tools, debugTool, map[string]any{"action": "log", "plugin_id": "acme.notes", "lines": 1}, root); strings.Contains(out, "earlier build") || !strings.Contains(out, "not defined") {
		t.Fatalf("%q", out)
	}
	if _, isErr = k.run(t, tools, debugTool, map[string]any{"action": "unload", "plugin_id": "acme.notes"}, root); isErr || k.changes[len(k.changes)-1] != "uninstall acme.notes" {
		t.Fatal(k.changes)
	}
	k.snap.Installed[len(k.snap.Installed)-1].RestoreVersion = "1.2.0"
	k.snap.Installed = append(k.snap.Installed[:1], k.snap.Installed[len(k.snap.Installed)-1])
	if _, isErr = k.run(t, tools, debugTool, map[string]any{"action": "unload", "plugin_id": "acme.notes"}, root); isErr || k.changes[len(k.changes)-1] != "restore acme.notes 1.2.0" {
		t.Fatal(k.changes)
	}
}

func TestDebugSaysWhyABuildDidNotStart(t *testing.T) {
	k := market()
	k.loadErr = connect.NewError(connect.CodeFailedPrecondition, errors.New("没有启动，已退回"))
	k.logs = map[string][]*kernelv1.PluginLogLine{"acme.notes": {{AtUnixMs: time.Now().Add(time.Hour).UnixMilli(), Text: "panic: nil map"}}}
	root, dir := pluginDir(t, `{"id":"acme.notes"}`)
	out, isErr := k.run(t, start(t, k), debugTool, map[string]any{"action": "load", "directory": dir}, root)
	if !isErr || !strings.Contains(out, "没有启动，已退回") || !strings.Contains(out, "panic: nil map") {
		t.Fatalf("%v %q", isErr, out)
	}
}

func TestDebugKeepsToItsOwn(t *testing.T) {
	k := market()
	tools := start(t, k)
	root, dir := pluginDir(t, `{"id":"acme.notes"}`)
	refused := func(what string, args map[string]any, want string, roots ...string) {
		t.Helper()
		if out, isErr := k.run(t, tools, debugTool, args, roots...); !isErr || !strings.Contains(out, want) {
			t.Errorf("%s: %v %q", what, isErr, out)
		}
	}
	refused("a folder outside", map[string]any{"action": "load", "directory": dir}, "outside this conversation", t.TempDir())
	refused("no folders", map[string]any{"action": "load", "directory": dir}, "outside this conversation")
	refused("an installed plugin", map[string]any{"action": "call", "plugin_id": "acme.old", "method": "/a.B/C"}, "not one being debugged", root)
	for _, mf := range []string{`{"id":"core.harness"}`, `{"id":"builtin.downloads"}`, `{"id":"acme.suite","kind":"suite","plugins":["acme.a","core.harness"]}`} {
		root, dir := pluginDir(t, mf)
		refused(mf, map[string]any{"action": "load", "directory": dir}, "cannot be replaced", root)
	}
	k.snap.Installed = append(k.snap.Installed, &pmv1.InstalledMarketPluginItem{Id: "acme.theirs", Enabled: true, DevelopmentDirectory: t.TempDir()})
	refused("someone else's build", map[string]any{"action": "log", "plugin_id": "acme.theirs"}, "outside this conversation", root)
	k.snap.Installed = append(k.snap.Installed, &pmv1.InstalledMarketPluginItem{Id: "acme.notes", Enabled: true, DevelopmentDirectory: dir})
	k.plugins = []*kernelv1.PluginStateSummary{{PluginId: "acme.notes", Enabled: true, Provides: []string{"shared"}}, {PluginId: "other", Provides: []string{"shared"}}}
	refused("no capability of its own", map[string]any{"action": "call", "plugin_id": "acme.notes", "method": "/a.B/C"}, "provides", root)
	refused("a path", map[string]any{"action": "call", "plugin_id": "acme.notes", "method": "/a.B/C/../../x"}, "must look like", root)
	if len(k.asked) > 0 || len(k.changes) > 0 {
		t.Errorf("asked %v, changed %v", k.asked, k.changes)
	}
}
