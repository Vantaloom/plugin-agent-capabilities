// 五个能力插件的界面都一样登记：「定制与扩展」里一页，会话设置里一页。停用哪个，它的两页就撤下。

import type { Context } from "cordis"
import type { LucideIcon } from "lucide-react"
import type * as React from "react"

import {
  CONVERSATION_SETTINGS_PAGES,
  type ConversationSettingsPageEntry,
} from "@vantaloom/plugin-sdk/plugins/conversation-settings/extension-points"
import { SETTINGS_DIALOG_IDS, settingsPagesList, type SettingsPageEntry } from "@vantaloom/plugin-sdk/plugins/settings/extension-points"
import { registerMessages, t } from "@vantaloom/plugin-sdk/shared/i18n"

import { MESSAGES, NS } from "./i18n"

export function capabilityPlugin(spec: {
  id: "skills" | "rules" | "memory" | "mcp" | "hooks"
  icon: LucideIcon
  order: number
  /** 不给就只有页头。 */
  page?: () => React.ReactNode
  sessionPage?: { order: number; render: (context: { conversationId: string }) => React.ReactNode }
  /** 别的登记（如技能的 `/skill` 命令）。 */
  extend?: (ctx: Context) => void
}) {
  const pluginId = `builtin.agent-${spec.id}` as const
  return {
    inject: ["ui", "backend", "conversations"],
    apply(ctx: Context) {
      ctx.effect(() => registerMessages(NS, MESSAGES, pluginId))
      const label = () => t(NS, `plugin.${pluginId}.name`)
      ctx.ui.contribute<SettingsPageEntry>(settingsPagesList(SETTINGS_DIALOG_IDS.extensions), {
        id: spec.id,
        group: "extensions",
        order: spec.order,
        label,
        icon: spec.icon,
        mode: "scroll",
        ...(spec.page ? { description: () => t(NS, `page.${spec.id}.description`), render: spec.page, pinnedByDefault: true } : {}),
      })
      if (spec.sessionPage) {
        ctx.ui.contribute<ConversationSettingsPageEntry>(CONVERSATION_SETTINGS_PAGES, {
          id: spec.id,
          order: spec.sessionPage.order,
          label,
          icon: spec.icon,
          description: () => t(NS, `session.${spec.id}.description`),
          render: spec.sessionPage.render,
        })
      }
      spec.extend?.(ctx)
    },
  }
}
