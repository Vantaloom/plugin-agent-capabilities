// 规则的界面：各智能体全局规则文件的设置页，会话设置里是工作区的规则文件。

import { ListChecksIcon } from "lucide-react"

import { capabilityPlugin } from "../../../ui/capability-plugin"
import { RulesSessionPage, RulesSettingsPage } from "./rules-editor"

export const { inject, apply } = capabilityPlugin({
  id: "rules",
  icon: ListChecksIcon,
  order: 2,
  page: () => <RulesSettingsPage />,
  sessionPage: { order: 25, render: ({ conversationId }) => <RulesSessionPage conversationId={conversationId} /> },
})
