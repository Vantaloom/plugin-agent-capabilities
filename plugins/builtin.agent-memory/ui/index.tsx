// 记忆的界面：设置页按智能体列出系统级记忆，会话设置里是本会话的记忆和项目自动记忆。

import { BrainIcon } from "lucide-react"

import { useConversation } from "@vantaloom/plugin-sdk/plugins/conversation-data/api"
import { useT } from "@vantaloom/plugin-sdk/shared/i18n"

import { capabilityPlugin } from "../../../ui/capability-plugin"
import { NS } from "../../../ui/i18n"
import { SessionReport } from "../../../ui/session-report"
import { MemoryScopeSection, ProjectAutoMemorySection } from "./memory-editor"
import { type AgentKind, useAgentKinds, useMemoryList } from "./memory-rpc"

function SettingsPage() {
  const _t = useT(NS)
  const kinds = useAgentKinds()
  if (kinds.status === "loading") return <p className="px-1 text-label text-muted-foreground">{_t("state.loading")}</p>
  if (kinds.status === "error") return <p className="px-1 text-label text-destructive">{_t("state.loadFailed", { error: kinds.error })}</p>
  return (
    <div className="flex flex-col gap-4">
      {kinds.data.map((kind) => (
        <AgentMemorySection key={kind.id} kind={kind} />
      ))}
    </div>
  )
}

/** 一种智能体的系统级记忆，它的所有会话共用。 */
function AgentMemorySection({ kind }: { kind: AgentKind }) {
  const _t = useT(NS)
  const [list, reload] = useMemoryList("system", { agentKind: kind.id })
  return <MemoryScopeSection scope="system" agentKind={kind.id} title={_t("memory.agentTitle", { agent: kind.name })} list={list} reload={reload} />
}

function SessionPage({ conversationId }: { conversationId: string }) {
  const _t = useT(NS)
  const { record } = useConversation(conversationId)
  const [list, reload] = useMemoryList("session", { conversationId })
  return (
    <div className="flex flex-col gap-4">
      <MemoryScopeSection
        scope="session"
        conversationId={conversationId}
        title={_t("level.session")}
        list={list}
        reload={reload}
        tag={record.trackMode === "official" ? _t("tag.officialNotLoaded") : undefined}
      />
      <ProjectAutoMemorySection conversationId={conversationId} />
      <SessionReport conversationId={conversationId} list="memory" kind="memory" icon={BrainIcon} title={_t("section.memory")} empty={_t("state.noFiles")} />
    </div>
  )
}

export const { inject, apply } = capabilityPlugin({
  id: "memory",
  icon: BrainIcon,
  order: 3,
  page: () => <SettingsPage />,
  sessionPage: { order: 30, render: ({ conversationId }) => <SessionPage conversationId={conversationId} /> },
})
