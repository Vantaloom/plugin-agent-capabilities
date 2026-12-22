// 输入框「/」里的 Vantaloom 技能（H9，照旧版）：第一层是命名空间「/skill」（这个会话有能用的技能才出现），选中或打「/skill 」
// 后按名字筛；打的字谁也不匹配时按名字平铺。选中落成 `/skill:名字` 记号（消息里任何位置、可多个），发出去时这一轮把技能
// 全文交给智能体照做（builtin.agent-skills 的每轮上下文）。官方订阅会话没有：Vantaloom 技能已挂成智能体自己的技能，经它自己的
// 命令用。

import { create } from "@bufbuild/protobuf"
import { AgentSkillsService, CommandMetaSchema, QosTier, type Skill } from "@vantaloom/contracts"
import type { Context } from "@vantaloom/workbench-kernel"

import type { PromptCommandItem } from "@vantaloom/plugin-sdk/plugins/composer/api"
import type { ComposerCommandSource } from "@vantaloom/plugin-sdk/plugins/conversation/extension-points"
import { t } from "@vantaloom/plugin-sdk/shared/i18n"

import { NS } from "../../../ui/i18n"
import { usableSkills } from "./usable-skills"

const CACHE_MS = 4000
const NAMESPACE = "skill"

function matches(query: string, ...fields: (string | undefined)[]): boolean {
  const q = query.trim().toLowerCase()
  return !q || fields.some((f) => (f ?? "").toLowerCase().includes(q))
}

export function skillItem(skill: Skill): PromptCommandItem {
  return {
    id: `skill:${skill.name}`,
    kind: "slash",
    insert: `/skill:${skill.name}`,
    display: skill.name,
    description: skill.description || undefined,
    group: t(NS, "composer.skillGroup"),
  }
}

export function skillCommandSource(ctx: Context): ComposerCommandSource {
  const cache = new Map<string, { at: number; skills: Promise<Skill[]> }>()
  const resolveNodeId = (conversationId: string): string => {
    const raw =
      ctx.conversations?.list?.().find((c) => c.id === conversationId)?.machine ??
      ctx.conversations?.get(conversationId).record.machine
    return ctx.backend?.normalizeNodeId ? ctx.backend.normalizeNodeId(raw) : (raw?.trim() || "local")
  }
  const load = (conversationId: string): Promise<Skill[]> => {
    const nodeId = resolveNodeId(conversationId)
    const cacheKey = `${nodeId}::${conversationId}`
    const hit = cache.get(cacheKey)
    if (hit && Date.now() - hit.at < CACHE_MS) return hit.skills
    const scopedBackend = ctx.backend?.forNode ? ctx.backend.forNode(nodeId) : ctx.backend
    const skills = scopedBackend.transport
      .client(AgentSkillsService)
      .listSkills({
        meta: create(CommandMetaSchema, {
          commandId: `skills-${Date.now()}`,
          qos: QosTier.P1_CONTROL,
          targetNodeId: nodeId,
        }),
        conversationId,
      })
      .then((res) => usableSkills(res.system, res.session))
    cache.set(cacheKey, { at: Date.now(), skills })
    skills.catch(() => cache.delete(cacheKey))
    return skills
  }
  const official = (conversationId: string) => ctx.conversations?.get(conversationId).record.trackMode === "official"

  return {
    id: "vantaloom-skills",
    order: 20,
    trigger: "slash",
    async search(query, { conversationId }) {
      if (official(conversationId)) return []
      const skills = await load(conversationId)
      if (skills.length === 0) return []
      if (matches(query, NAMESPACE, t(NS, "composer.skillNamespace"))) {
        return [
          {
            id: "ns:skill",
            kind: "slash",
            insert: "/skill",
            display: NAMESPACE,
            description: t(NS, "composer.skillNamespace"),
            group: t(NS, "composer.commandGroup"),
            namespace: true,
            argProviderId: NAMESPACE,
          },
        ]
      }
      // 打的字不是命名空间：按名字平铺，选中直接落成记号。
      return skills.filter((s) => matches(query, s.name, s.description)).map(skillItem)
    },
    async args(argProviderId, query, { conversationId }) {
      if (argProviderId !== NAMESPACE || official(conversationId)) return []
      const skills = await load(conversationId)
      return skills.filter((s) => matches(query, s.name, s.description)).map(skillItem)
    },
  }
}
