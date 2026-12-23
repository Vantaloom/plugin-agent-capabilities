package plugintools

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"connectrpc.com/connect"

	commonv1 "vantaloom.dev/proto/gen/vantaloom/common/v1"
	harnessv1 "vantaloom.dev/proto/gen/vantaloom/harness/v1"
	pmv1 "vantaloom.dev/proto/gen/vantaloom/plugins/plugin_market/v1"
)

const maxFound = 15

func (t *Tools) snapshot(ctx context.Context) (*pmv1.MarketSnapshot, error) {
	res, err := t.market.GetMarketSnapshot(ctx, connect.NewRequest(&pmv1.GetMarketSnapshotRequest{Target: &commonv1.NodeTarget{NodeId: "local"}}))
	if err != nil {
		return nil, fmt.Errorf("read the plugin market: %s", reasonOf(err))
	}
	return res.Msg.GetSnapshot(), nil
}

func installedOf(snap *pmv1.MarketSnapshot, id string) *pmv1.InstalledMarketPluginItem {
	for _, p := range snap.GetInstalled() {
		if strings.EqualFold(p.GetId(), id) {
			return p
		}
	}
	return nil
}

// offered is the package the market has for an id: the package's own, or that of a plugin inside it.
func offered(snap *pmv1.MarketSnapshot, id string) *pmv1.MarketPluginItem {
	for _, p := range snap.GetCatalog() {
		if strings.EqualFold(p.GetId(), id) {
			return p
		}
	}
	for _, p := range snap.GetCatalog() {
		if p.GetKind() == "suite" && slices.Contains(p.GetMembers(), id) {
			return p
		}
	}
	return nil
}

func (t *Tools) find(ctx context.Context, m *harnessv1.InvokeCapabilityToolRequest) (string, error) {
	var a struct {
		Query string `json:"query"`
	}
	if err := argsOf(m, &a); err != nil {
		return "", err
	}
	snap, err := t.snapshot(ctx)
	if err != nil {
		return "", err
	}
	words := strings.Fields(strings.ToLower(a.Query))
	var sb strings.Builder
	if len(words) == 0 {
		sb.WriteString("Installed:\n")
		for _, p := range snap.GetInstalled() {
			line := p.GetId() + " " + p.GetVersion() + " — " + p.GetName()
			if c := offered(snap, p.GetId()); c != nil && c.GetSummary() != "" {
				line += ": " + c.GetSummary()
			}
			sb.WriteString("- " + line + stateOf(p) + "\n")
		}
		return strings.TrimSpace(sb.String()), nil
	}
	var hits []*pmv1.MarketPluginItem
	for _, p := range snap.GetCatalog() {
		text := strings.ToLower(searchText(p))
		if !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, w) }) {
			hits = append(hits, p)
		}
	}
	slices.SortStableFunc(hits, func(x, y *pmv1.MarketPluginItem) int { return int(y.GetInstalls()) - int(x.GetInstalls()) })
	if len(hits) == 0 {
		if snap.GetCatalogError() != "" {
			return "", fmt.Errorf("the market list could not be refreshed: %s", snap.GetCatalogError())
		}
		return fmt.Sprintf("The market has nothing for %q (%d plugins in all).", a.Query, len(snap.GetCatalog())), nil
	}
	for i, p := range hits {
		if i == maxFound {
			fmt.Fprintf(&sb, "… and %d more; use narrower words.\n", len(hits)-maxFound)
			break
		}
		fmt.Fprintf(&sb, "- %s %s — %s: %s", p.GetId(), p.GetVersion(), p.GetName(), p.GetSummary())
		if in := installedOf(snap, p.GetId()); in == nil {
			sb.WriteString(" [not installed]")
		} else {
			sb.WriteString(" [installed " + in.GetVersion() + "]" + stateOf(in))
		}
		sb.WriteString("\n")
	}
	return strings.TrimSpace(sb.String()), nil
}

func searchText(p *pmv1.MarketPluginItem) string {
	parts := []string{p.GetId(), p.GetName(), p.GetSummary(), p.GetDescription(), p.GetPublisher()}
	for _, tr := range p.GetTranslations() {
		parts = append(parts, tr.GetName(), tr.GetSummary(), tr.GetDescription())
	}
	parts = append(parts, p.GetMembers()...)
	for _, member := range p.GetMemberInfo() {
		parts = append(parts, member.GetName(), member.GetSummary())
	}
	return strings.Join(parts, "\n")
}

func stateOf(p *pmv1.InstalledMarketPluginItem) string {
	switch {
	case p.GetProblem() != "":
		return " (cannot run: " + p.GetProblem() + ")"
	case p.GetDevelopmentDirectory() != "":
		return " (loaded from " + p.GetDevelopmentDirectory() + ")"
	case !p.GetEnabled() && p.GetKind() != "suite":
		return " (turned off)"
	}
	return ""
}

func (t *Tools) install(ctx context.Context, m *harnessv1.InvokeCapabilityToolRequest) (string, error) {
	var a struct {
		PluginID string `json:"plugin_id"`
		Reason   string `json:"reason"`
	}
	if err := argsOf(m, &a); err != nil {
		return "", err
	}
	if err := t.atHome(m); err != nil {
		return "", err
	}
	id := strings.TrimSpace(a.PluginID)
	if id == "" {
		return "", errors.New("plugin_id is required")
	}
	snap, err := t.snapshot(ctx)
	if err != nil {
		return "", err
	}
	p := offered(snap, id)
	if p == nil {
		return "", fmt.Errorf("the market has no plugin %q; look it up with %s", id, findTool)
	}
	if !p.GetSignatureVerified() {
		return "", fmt.Errorf("%s is not signed by a publisher this Vantaloom trusts, so only the user can install it, in the market", p.GetId())
	}
	in := installedOf(snap, p.GetId())
	verb := "安装"
	if in != nil {
		if in.GetDevelopmentDirectory() != "" {
			return "", fmt.Errorf("%s is loaded from %s; unload it first", p.GetId(), in.GetDevelopmentDirectory())
		}
		if in.GetVersion() == p.GetVersion() {
			return fmt.Sprintf("%s %s is installed already.%s", p.GetId(), p.GetVersion(), stateOf(in)), nil
		}
		verb = "更新"
	}

	var also []string
	for _, r := range p.GetRequires() {
		if r.GetState() == "install" || r.GetState() == "update" {
			also = append(also, firstNonEmpty(r.GetName(), r.GetPackageId()))
		}
	}
	title := fmt.Sprintf("%s插件「%s」", verb, p.GetName())
	if err := t.askUser(ctx, m, title, installDetail(p, in, also, a.Reason)); err != nil {
		return "", err
	}
	planned, version, err := t.startInstall(ctx, p.GetId(), in != nil, true)
	if err == nil && len(planned) > 0 {
		// What it needs may need more in turn. Whatever the card did not name, the user is asked about.
		names := make([]string, 0, len(planned))
		for _, c := range planned {
			names = append(names, c.GetName())
		}
		if slices.ContainsFunc(names, func(n string) bool { return !slices.Contains(also, n) }) {
			if err := t.askUser(ctx, m, title, installDetail(p, in, names, a.Reason)); err != nil {
				return "", err
			}
		}
		also = names
		_, version, err = t.startInstall(ctx, p.GetId(), in != nil, false)
	}
	if err != nil {
		return "", fmt.Errorf("the user agreed, but it could not be installed: %s", reasonOf(err))
	}
	out := fmt.Sprintf("Installed %s %s.", p.GetId(), version)
	if len(also) > 0 {
		out += " Along with it: " + strings.Join(also, ", ") + "."
	}
	return out + " Tools it brings are there from the user's next message.", nil
}

func installDetail(p *pmv1.MarketPluginItem, in *pmv1.InstalledMarketPluginItem, also []string, reason string) []string {
	version := "版本 " + p.GetVersion()
	if in != nil {
		version = fmt.Sprintf("版本 %s → %s", in.GetVersion(), p.GetVersion())
	}
	lines := []string{fmt.Sprintf("%s · %s · %s", p.GetId(), version, firstNonEmpty(p.GetPublisher(), "未知发布者"))}
	if p.GetSummary() != "" {
		lines = append(lines, p.GetSummary())
	}
	if len(also) > 0 {
		lines = append(lines, "一起安装或更新："+strings.Join(also, "、"))
	}
	if reason = strings.TrimSpace(reason); reason != "" {
		lines = append(lines, "理由："+reason)
	}
	return lines
}

// startInstall installs or updates, and returns once it is done. With askFirst it instead returns, untouched, what else
// it would have to change, if there is anything.
func (t *Tools) startInstall(ctx context.Context, id string, update, askFirst bool) ([]*pmv1.PlannedChange, string, error) {
	if update {
		res, err := t.market.UpdateMarketPlugin(ctx, connect.NewRequest(&pmv1.UpdateMarketPluginRequest{Meta: localCommand(), PluginId: id, AskFirst: askFirst}))
		if err != nil {
			return nil, "", err
		}
		return res.Msg.GetAlso(), res.Msg.GetUpdated().GetVersion(), failure(res.Msg.GetErrorMessage())
	}
	res, err := t.market.InstallMarketPlugin(ctx, connect.NewRequest(&pmv1.InstallMarketPluginRequest{Meta: localCommand(), PluginId: id, AskFirst: askFirst}))
	if err != nil {
		return nil, "", err
	}
	return res.Msg.GetAlso(), res.Msg.GetInstalled().GetVersion(), failure(res.Msg.GetErrorMessage())
}

func localCommand() *commonv1.CommandMeta { return &commonv1.CommandMeta{TargetNodeId: "local"} }

func failure(msg string) error {
	if msg == "" {
		return nil
	}
	return errors.New(msg)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}
