package plugintools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"

	harnessv1 "vantaloom.dev/proto/gen/vantaloom/harness/v1"
	kernelv1 "vantaloom.dev/proto/gen/vantaloom/kernel/v1"
	pmv1 "vantaloom.dev/proto/gen/vantaloom/plugins/plugin_market/v1"
	"vantaloom.dev/sdk/go/pluginapi"
)

const (
	defaultLogLines = 100
	maxReplyBytes   = 48 << 10
	callTimeout     = 60 * time.Second
)

type debugArgs struct {
	Action    string          `json:"action"`
	Directory string          `json:"directory"`
	PluginID  string          `json:"plugin_id"`
	Method    string          `json:"method"`
	Request   json.RawMessage `json:"request"`
	Lines     int             `json:"lines"`
}

func (t *Tools) debug(ctx context.Context, m *harnessv1.InvokeCapabilityToolRequest) (string, error) {
	var a debugArgs
	if err := argsOf(m, &a); err != nil {
		return "", err
	}
	if err := t.atHome(m); err != nil {
		return "", err
	}
	a.PluginID = strings.TrimSpace(a.PluginID)
	switch a.Action {
	case "load":
		return t.load(ctx, m, a.Directory)
	case "log", "call", "unload":
		if a.PluginID == "" {
			return "", errors.New("plugin_id is required")
		}
	default:
		return "", fmt.Errorf("unknown action %q", a.Action)
	}
	p, err := t.underDevelopment(ctx, m, a.PluginID)
	if err != nil {
		return "", err
	}
	switch a.Action {
	case "log":
		return t.log(ctx, p.plugins, a.PluginID, a.Lines)
	case "call":
		return t.call(ctx, a)
	default:
		return t.unload(ctx, p)
	}
}

// devPackage is a package loaded from a folder.
type devPackage struct {
	id      string
	name    string
	plugins []string // itself, or the plugins of a suite
	restore string   // the version it took the place of; "" = there was none
}

// underDevelopment is the loaded package a plugin belongs to. Only what was loaded from this conversation's folders is
// the agent's to look into.
func (t *Tools) underDevelopment(ctx context.Context, m *harnessv1.InvokeCapabilityToolRequest, id string) (devPackage, error) {
	snap, err := t.snapshot(ctx)
	if err != nil {
		return devPackage{}, err
	}
	for _, p := range snap.GetInstalled() {
		pkg := devPackage{id: p.GetId(), name: p.GetName(), plugins: pluginsOf(p), restore: p.GetRestoreVersion()}
		if p.GetId() != id && !slices.Contains(pkg.plugins, id) {
			continue
		}
		dir := p.GetDevelopmentDirectory()
		if dir == "" {
			return devPackage{}, fmt.Errorf("%s is an installed plugin, not one being debugged", id)
		}
		if _, err := insideFolders(dir, m); err != nil {
			return devPackage{}, err
		}
		return pkg, nil
	}
	return devPackage{}, fmt.Errorf("%s is not loaded; load its folder first", id)
}

func pluginsOf(p *pmv1.InstalledMarketPluginItem) []string {
	if p.GetKind() != "suite" {
		return []string{p.GetId()}
	}
	var ids []string
	for _, member := range p.GetPlugins() {
		ids = append(ids, member.GetId())
	}
	return ids
}

// insideFolders is a folder's real path, which has to be in one of the conversation's folders.
func insideFolders(dir string, m *harnessv1.InvokeCapabilityToolRequest) (string, error) {
	dir = strings.TrimSpace(dir)
	if !filepath.IsAbs(dir) {
		return "", errors.New("directory must be an absolute path")
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	for _, root := range append([]string{m.GetWorkspaceRoot()}, m.GetWorkspaceRoots()...) {
		if root = strings.TrimSpace(root); root == "" {
			continue
		}
		if root, err = filepath.EvalSymlinks(root); err != nil {
			continue
		}
		if rel, err := filepath.Rel(root, real); err == nil && filepath.IsLocal(rel) {
			return real, nil
		}
	}
	return "", fmt.Errorf("%s is outside this conversation's folders", dir)
}

type devManifest struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Kind    string   `json:"kind"`
	Plugins []string `json:"plugins"`
}

func readManifest(dir string) (devManifest, error) {
	var mf devManifest
	raw, err := os.ReadFile(filepath.Join(dir, "plugin.json"))
	if err != nil {
		return mf, err
	}
	if err := json.Unmarshal(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")), &mf); err != nil {
		return mf, fmt.Errorf("plugin.json: %w", err)
	}
	if mf.ID = strings.TrimSpace(mf.ID); mf.ID == "" {
		return mf, errors.New("plugin.json has no id")
	}
	if mf.Kind != "suite" {
		mf.Plugins = []string{mf.ID}
	}
	for _, id := range append([]string{mf.ID}, mf.Plugins...) {
		if pluginapi.IsBase(id) || strings.HasPrefix(strings.ToLower(id), "core.") {
			return mf, fmt.Errorf("%s is part of Vantaloom's base and cannot be replaced", id)
		}
	}
	return mf, nil
}

func (t *Tools) load(ctx context.Context, m *harnessv1.InvokeCapabilityToolRequest, directory string) (string, error) {
	dir, err := insideFolders(directory, m)
	if err != nil {
		return "", err
	}
	mf, err := readManifest(dir)
	if err != nil {
		return "", err
	}
	if err := t.allowLoad(ctx, m, dir, mf); err != nil {
		return "", err
	}
	since := time.Now()
	res, err := t.market.InstallMarketPlugin(ctx, connect.NewRequest(&pmv1.InstallMarketPluginRequest{
		Meta: localCommand(), PluginId: mf.ID, DevelopmentDirectory: dir,
	}))
	if err == nil {
		err = failure(res.Msg.GetErrorMessage())
	}
	lines, logErr := t.logLines(ctx, mf.Plugins, 0, since)
	if logErr != nil {
		lines = []string{"(the log could not be read: " + reasonOf(logErr) + ")"}
	}
	if err != nil {
		return "", errors.New(strings.Join(append([]string{"it did not load: " + reasonOf(err)}, lines...), "\n"))
	}
	states, err := t.states(ctx, mf.Plugins)
	if err != nil {
		return "", err
	}
	out := append([]string{"Loaded " + mf.ID + " from " + dir + "."}, states...)
	if len(lines) > 0 {
		out = append(append(out, "Log:"), lines...)
	}
	return strings.Join(out, "\n"), nil
}

// allowLoad asks the user once for each folder of a conversation: writing a plugin means loading it many times over.
func (t *Tools) allowLoad(ctx context.Context, m *harnessv1.InvokeCapabilityToolRequest, dir string, mf devManifest) error {
	key := strings.Join(append([]string{m.GetConversationId(), dir, mf.ID}, mf.Plugins...), "\x00")
	t.mu.Lock()
	ok := t.approved[key]
	t.mu.Unlock()
	if ok {
		return nil
	}
	snap, err := t.snapshot(ctx)
	if err != nil {
		return err
	}
	detail := []string{mf.ID, dir}
	for _, p := range snap.GetInstalled() {
		if p.GetId() == mf.ID || slices.ContainsFunc(pluginsOf(p), func(id string) bool { return slices.Contains(mf.Plugins, id) }) {
			detail = append(detail, fmt.Sprintf("会替换正在用的「%s」%s", p.GetName(), p.GetVersion()))
		}
	}
	detail = append(detail, "这个会话再次加载这个文件夹时不再问")
	if err := t.askUser(ctx, m, fmt.Sprintf("运行正在开发的插件「%s」", firstNonEmpty(mf.Name, mf.ID)), detail); err != nil {
		return err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.approved == nil {
		t.approved = map[string]bool{}
	}
	t.approved[key] = true
	return nil
}

func (t *Tools) summaries(ctx context.Context) ([]*kernelv1.PluginStateSummary, error) {
	res, err := t.plugins.ListPlugins(ctx, connect.NewRequest(&kernelv1.ListPluginsRequest{}))
	if err != nil {
		return nil, fmt.Errorf("read the plugin states: %s", reasonOf(err))
	}
	return res.Msg.GetPlugins(), nil
}

func (t *Tools) states(ctx context.Context, ids []string) ([]string, error) {
	all, err := t.summaries(ctx)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, p := range all {
		if !slices.Contains(ids, p.GetPluginId()) {
			continue
		}
		state := strings.ToLower(strings.TrimPrefix(p.GetRuntimeState().String(), "PLUGIN_RUNTIME_STATE_"))
		if p.GetProblem() != "" {
			state = "cannot run: " + p.GetProblem()
		} else if state == "sleeping" {
			state = "ready (its backend starts with the first call)"
		}
		out = append(out, "- "+p.GetPluginId()+": "+state)
	}
	return out, nil
}

func (t *Tools) log(ctx context.Context, plugins []string, id string, limit int) (string, error) {
	if slices.Contains(plugins, id) {
		plugins = []string{id}
	}
	if limit <= 0 {
		limit = defaultLogLines
	}
	lines, err := t.logLines(ctx, plugins, limit, time.Time{})
	if err != nil {
		return "", err
	}
	if len(lines) == 0 {
		return "The log is empty: it has not printed anything yet.", nil
	}
	return strings.Join(lines, "\n"), nil
}

// logLines are the newest lines about the plugins since a moment, oldest first. A plugin without a log has none.
func (t *Tools) logLines(ctx context.Context, plugins []string, limit int, since time.Time) ([]string, error) {
	type line struct {
		plugin string
		*kernelv1.PluginLogLine
	}
	var all []line
	for _, id := range plugins {
		res, err := t.processes.GetPluginLog(ctx, connect.NewRequest(&kernelv1.GetPluginLogRequest{PluginId: id, Limit: uint32(limit)}))
		if connect.CodeOf(err) == connect.CodeFailedPrecondition {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, l := range res.Msg.GetLines() {
			if since.IsZero() || l.GetAtUnixMs() >= since.UnixMilli() {
				all = append(all, line{id, l})
			}
		}
	}
	slices.SortStableFunc(all, func(a, b line) int { return int(a.GetAtUnixMs() - b.GetAtUnixMs()) })
	if limit > 0 && len(all) > limit {
		all = all[len(all)-limit:]
	}
	out := make([]string, 0, len(all))
	for _, l := range all {
		who := map[kernelv1.PluginLogSource]string{
			kernelv1.PluginLogSource_PLUGIN_LOG_SOURCE_HOST: "vantaloom",
			kernelv1.PluginLogSource_PLUGIN_LOG_SOURCE_PAGE: "page",
		}[l.GetSource()]
		if who == "" {
			who = "output"
		}
		if len(plugins) > 1 {
			who = l.plugin + " " + who
		}
		out = append(out, time.UnixMilli(l.GetAtUnixMs()).Format("15:04:05.000")+" ["+who+"] "+l.GetText())
	}
	return out, nil
}

var rpcPath = regexp.MustCompile(`^/[A-Za-z0-9_.]+/[A-Za-z0-9_]+$`)

// call sends a request to the plugin's backend. It goes by a capability no other running plugin offers, so whatever
// path is asked for, it reaches this plugin's process and no other.
func (t *Tools) call(ctx context.Context, a debugArgs) (string, error) {
	if !rpcPath.MatchString(a.Method) {
		return "", errors.New("method must look like /package.Service/Method")
	}
	all, err := t.summaries(ctx)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(all, func(p *kernelv1.PluginStateSummary) bool { return p.GetPluginId() == a.PluginID })
	if i < 0 {
		return "", fmt.Errorf("%s has no backend (for a package, name the plugin in it)", a.PluginID)
	}
	if p := all[i].GetProblem(); p != "" {
		return "", fmt.Errorf("%s cannot run: %s", a.PluginID, p)
	}
	if !all[i].GetEnabled() {
		return "", fmt.Errorf("%s is turned off", a.PluginID)
	}
	capability := ""
	for _, c := range all[i].GetProvides() {
		if !slices.ContainsFunc(all, func(p *kernelv1.PluginStateSummary) bool {
			return p.GetPluginId() != a.PluginID && slices.Contains(p.GetProvides(), c)
		}) {
			capability = c
			break
		}
	}
	if capability == "" {
		return "", errors.New(`its plugin.json has to list a capability of its own under "provides"; calls are routed by it`)
	}
	body := bytes.TrimSpace(a.Request)
	if len(body) == 0 || string(body) == "null" {
		body = []byte("{}")
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.kernelURL+a.Method, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Connect-Protocol-Version", "1")
	began := time.Now()
	res, err := t.clientFor(capability).Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	reply, err := io.ReadAll(io.LimitReader(res.Body, maxReplyBytes+1))
	if err != nil {
		return "", err
	}
	cut := ""
	if len(reply) > maxReplyBytes {
		reply, cut = reply[:maxReplyBytes], "\n… (cut)"
	}
	text := fmt.Sprintf("HTTP %d, %d ms\n%s%s", res.StatusCode, time.Since(began).Milliseconds(), strings.ToValidUTF8(string(reply), "�"), cut)
	if res.StatusCode != http.StatusOK {
		return "", errors.New(text)
	}
	return text, nil
}

func (t *Tools) unload(ctx context.Context, p devPackage) (string, error) {
	if p.restore != "" {
		res, err := t.market.RollbackMarketPlugin(ctx, connect.NewRequest(&pmv1.RollbackMarketPluginRequest{Meta: localCommand(), PluginId: p.id, TargetVersion: p.restore}))
		if err == nil {
			err = failure(res.Msg.GetErrorMessage())
		}
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("Unloaded %s; version %s is back.", p.id, p.restore), nil
	}
	res, err := t.market.UninstallMarketPlugin(ctx, connect.NewRequest(&pmv1.UninstallMarketPluginRequest{Meta: localCommand(), PluginId: p.id}))
	if err == nil {
		err = failure(res.Msg.GetErrorMessage())
	}
	if err != nil {
		return "", err
	}
	return "Unloaded " + p.id + ".", nil
}
