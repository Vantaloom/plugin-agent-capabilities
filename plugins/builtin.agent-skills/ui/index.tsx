// 技能的界面：系统级技能的设置页、会话设置里的一页，以及输入框的「/skill」。

import { ZapIcon } from "lucide-react"

import { CONVERSATION_LISTS, type ComposerCommandSource } from "@vantaloom/plugin-sdk/plugins/conversation/extension-points"
import { useT } from "@vantaloom/plugin-sdk/shared/i18n"

import { capabilityPlugin } from "../../../ui/capability-plugin"
import { NS } from "../../../ui/i18n"
import { SessionReport } from "../../../ui/session-report"
import { skillCommandSource } from "./skill-command-source"
import { SkillScopeSection } from "./skills-manager"
import { useSkillList } from "./skills-rpc"

function SettingsPage() {
  const [list, reload] = useSkillList()
  return <SkillScopeSection scope="system" list={list} reload={reload} />
}

function SessionPage({ conversationId }: { conversationId: string }) {
  const _t = useT(NS)
  const [list, reload] = useSkillList(conversationId)
  return (
    <div className="flex flex-col gap-4">
      <SkillScopeSection scope="session" conversationId={conversationId} list={list} reload={reload} />
      <SessionReport conversationId={conversationId} list="skills" kind="skill" icon={ZapIcon} title={_t("section.skills")} empty={_t("state.noSkills")} />
    </div>
  )
}

export const { inject, apply } = capabilityPlugin({
  id: "skills",
  icon: ZapIcon,
  order: 1,
  page: () => <SettingsPage />,
  sessionPage: { order: 20, render: ({ conversationId }) => <SessionPage conversationId={conversationId} /> },
  extend: (ctx) => ctx.ui.contribute<ComposerCommandSource>(CONVERSATION_LISTS.commandSources, skillCommandSource(ctx)),
})
