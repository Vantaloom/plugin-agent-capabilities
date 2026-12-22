// 会话设置里「智能体报告已加载」的那一节：这个会话的智能体自己报告加载了哪些技能或记忆（acp-host 的 InspectSession）。
// 报不了的（还没连上，或适配器不自报）写「未连接」「未报告」，不按约定的位置去猜。

import type { LucideIcon } from "lucide-react"

import { useT } from "@vantaloom/plugin-sdk/shared/i18n"

import { SectionEmpty, SourceRows, SourceSection } from "./context-source-list"
import { type SourceKind, sourcesOfKind, useSessionContext } from "./context-sources"
import { NS } from "./i18n"

export function SessionReport({
  conversationId,
  list,
  kind,
  icon: Icon,
  title,
  empty,
}: {
  conversationId: string
  list: "skills" | "memory"
  kind: SourceKind
  icon: LucideIcon
  title: string
  empty: string
}) {
  const _t = useT(NS)
  const state = useSessionContext(conversationId)
  if (state.status === "loading") return <p className="text-label text-muted-foreground">{_t("state.loading")}</p>
  if (state.status === "error") return <p className="text-label text-destructive">{_t("state.loadFailed", { error: state.error })}</p>
  const reported = state.data[list]
  const sources = state.data.connected && reported?.known ? sourcesOfKind(reported.items, [kind]) : undefined
  return (
    <>
      <h3 className="px-1 text-label font-medium text-muted-foreground">{_t("group.agentLoaded")}</h3>
      <SourceSection icon={<Icon />} title={title} count={sources?.length}>
        {!state.data.connected ? (
          <SectionEmpty title={_t("state.notConnected")} />
        ) : !sources ? (
          <SectionEmpty title={_t("state.unknown")} />
        ) : sources.length === 0 ? (
          <SectionEmpty title={empty} />
        ) : (
          <SourceRows sources={sources} />
        )}
      </SourceSection>
    </>
  )
}
