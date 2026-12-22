// 语言服务：「定制与扩展」里的一页，内容还没做，只有页头。

import { CodeXmlIcon } from "lucide-react"
import type { Context } from "@vantaloom/workbench-kernel"

import { SETTINGS_DIALOG_IDS, settingsPagesList, type SettingsPageEntry } from "@vantaloom/plugin-sdk/plugins/settings/extension-points"
import { registerMessages, t } from "@vantaloom/plugin-sdk/shared/i18n"

import { MESSAGES, NS } from "./i18n"

export const inject = ["ui"]

export function apply(ctx: Context): void {
  ctx.effect(() => registerMessages(NS, MESSAGES, "builtin.language-servers"))
  ctx.ui.contribute<SettingsPageEntry>(settingsPagesList(SETTINGS_DIALOG_IDS.extensions), {
    id: "language-servers",
    group: "extensions",
    order: 40,
    label: t(NS, "plugin.name"),
    icon: CodeXmlIcon,
    description: "把已装好的语言服务器接进智能体：诊断、跳转、引用、符号。",
    mode: "scroll",
  })
}
