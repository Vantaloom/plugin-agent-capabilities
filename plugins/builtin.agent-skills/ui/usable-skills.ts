import type { Skill } from "@vantaloom/contracts"

/** 这个会话能点名的技能：没停用、读得出来、系统级的没被同名会话级盖住（和交给智能体的清单同一份）。 */
export function usableSkills(system: readonly Skill[], session: readonly Skill[]): Skill[] {
  const ok = (s: Skill) => s.enabled && !s.error
  const own = session.filter(ok)
  const hidden = new Set(own.map((s) => s.name))
  return [...own, ...system.filter((s) => ok(s) && !s.shadowed && !hidden.has(s.name))].sort((a, b) =>
    a.name.localeCompare(b.name)
  )
}
