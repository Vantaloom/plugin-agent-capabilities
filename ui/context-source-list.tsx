// 技能 / 规则 / 记忆 / MCP 服务的一行与一节：定制与扩展里的页和会话设置里的页共用。

import * as React from "react"
import type { AgentContextSource } from "@vantaloom/contracts"
import { CopyIcon } from "lucide-react"

import { copyTextToClipboard } from "@vantaloom/ui/lib/clipboard"
import { useContributions } from "@vantaloom/workbench-kernel"
import { RuntimeBrandIcon } from "@vantaloom/plugin-sdk/plugins/acp/api"
import { ACP_AGENT_KINDS, type AcpAgentKindEntry, pickAcpAgentKind } from "@vantaloom/plugin-sdk/plugins/acp/extension-points"
import { EmptyState } from "@vantaloom/plugin-sdk/shared/empty-state"
import { Hint } from "@vantaloom/plugin-sdk/shared/hint"
import { useT } from "@vantaloom/plugin-sdk/shared/i18n"

import { limitedModes } from "./context-sources"
import { MESSAGES, NS } from "./i18n"

/** 各家的范围词：Claude Code 的设置来源名归到同一套词，认识的翻译，不认识的原样显示。 */
const SCOPE_ALIASES: Record<string, string> = {
  userSettings: "user",
  projectSettings: "project",
  localSettings: "local",
  policySettings: "managed",
}

function useScopeLabel() {
  const _t = useT(NS)
  return React.useCallback(
    (raw: string) => {
      const [head, ...rest] = raw.split(" · ")
      const scope = SCOPE_ALIASES[head ?? ""] ?? head ?? ""
      const key = `scope.${scope}`
      const label = key in MESSAGES.zh ? _t(key) : scope
      return [label, ...rest].join(" · ")
    },
    [_t]
  )
}

/** 统一来源标记：认识的智能体带对应品牌图标，多家共享同一目录（如 ~/.agents/skills）时并列展示。 */
export function SourceBadges({
  source,
  sources,
}: {
  source?: string
  sources?: readonly string[]
}) {
  const _t = useT(NS)
  const agentKinds = useContributions<AcpAgentKindEntry>(ACP_AGENT_KINDS)
  const items = React.useMemo(() => {
    const raw = sources && sources.length > 0 ? sources : source ? [source] : []
    const seen = new Set<string>()
    const out: string[] = []
    for (const s of raw) {
      const trimmed = s.trim()
      if (!trimmed || seen.has(trimmed)) continue
      seen.add(trimmed)
      out.push(trimmed)
    }
    return out
  }, [source, sources])

  if (items.length === 0) return null

  return (
    <span className="inline-flex shrink-0 items-center gap-1">
      {items.map((id) => {
        const kindHit = pickAcpAgentKind(agentKinds, id)
        const key = `source.${id}`
        const label = key in MESSAGES.zh ? _t(key) : (kindHit?.defaultName ?? id)
        const showBrandIcon = id === "vantaloom" || Boolean(kindHit)
        return (
          <span
            key={id}
            className="inline-flex items-center gap-1 rounded-md bg-muted/70 px-1.5 py-0.5 text-caption text-muted-foreground"
          >
            {showBrandIcon ? (
              <RuntimeBrandIcon runtimeId={id} className="size-3 shrink-0" />
            ) : null}
            <span>{label}</span>
          </span>
        )
      })}
    </span>
  )
}

export function SourceSection({
  icon,
  title,
  count,
  tag,
  actions,
  children,
}: {
  icon: React.ReactNode
  title: React.ReactNode
  count?: number
  /** 标题后面的一个状态词（比如「官方订阅不加载」）。 */
  tag?: string
  /** 标题行右侧的按钮。 */
  actions?: React.ReactNode
  children: React.ReactNode
}) {
  return (
    <section className="overflow-hidden rounded-xl border border-border">
      <header className="flex h-11 items-center gap-2 border-b border-border px-4 text-body font-semibold text-foreground [&_svg]:size-4 [&_svg]:text-muted-foreground">
        {icon}
        {title}
        {tag ? <span className="text-label font-normal text-muted-foreground">{tag}</span> : null}
        {count !== undefined ? (
          <span className="ml-auto text-label font-normal tabular-nums text-muted-foreground">{count}</span>
        ) : null}
        {actions ? <div className={count !== undefined ? "flex items-center gap-1" : "ml-auto flex items-center gap-1"}>{actions}</div> : null}
      </header>
      {children}
    </section>
  )
}

export function SectionEmpty({ title }: { title: string }) {
  return <EmptyState compact title={title} />
}

export function SourceRows({ sources, showKind = false }: { sources: readonly AgentContextSource[]; showKind?: boolean }) {
  return (
    <ul>
      {sources.map((s, i) => (
        <SourceRow key={`${s.kind}:${s.path}:${s.name}:${i}`} source={s} showKind={showKind} />
      ))}
    </ul>
  )
}

function SourceRow({ source, showKind }: { source: AgentContextSource; showKind: boolean }) {
  const _t = useT(NS)
  const scopeLabel = useScopeLabel()
  const secondary = source.description || source.detail || (source.kind === "skill" ? "" : source.path)
  const modes = limitedModes(source.modes)
  const tags: string[] = []
  if (showKind && (source.kind === "instructions" || source.kind === "memory")) tags.push(_t(`kind.${source.kind}`))
  if (source.scope) tags.push(scopeLabel(source.scope))
  if (modes.length > 0) tags.push(_t("modes.only", { modes: modes.map((m) => _t(`modes.${m}`)).join(" / ") }))
  return (
    <li className="flex min-h-10 items-center gap-3 border-b border-border/60 px-4 py-1.5 text-label last:border-b-0">
      {source.path ? (
        <Hint label={source.path} side="top">
          <span className="max-w-56 shrink-0 truncate text-foreground">{source.name}</span>
        </Hint>
      ) : (
        <span className="max-w-56 shrink-0 truncate text-foreground">{source.name}</span>
      )}
      {secondary ? (
        <Hint label={secondary} side="top">
          <span className="min-w-0 flex-1 truncate text-muted-foreground contain-inline-size">{secondary}</span>
        </Hint>
      ) : (
        <span className="flex-1" />
      )}
      {source.status === "disabled" ? <span className="shrink-0 text-muted-foreground">{_t("status.disabled")}</span> : null}
      {source.tokens > 0n ? (
        <span className="shrink-0 tabular-nums text-muted-foreground">{_t("tokens", { count: source.tokens.toLocaleString() })}</span>
      ) : null}
      {tags.length > 0 ? <span className="shrink-0 text-muted-foreground">{tags.join(" · ")}</span> : null}
      {source.path ? (
        <Hint label={_t("copyPath")} side="top">
          <button
            type="button"
            aria-label={_t("copyPath")}
            className="shrink-0 rounded-md p-1 text-muted-foreground hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring [&_svg]:size-3.5"
            onClick={() => void copyTextToClipboard(source.path)}
          >
            <CopyIcon />
          </button>
        </Hint>
      ) : null}
    </li>
  )
}
