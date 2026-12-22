import assert from "node:assert/strict"
import { describe, it } from "node:test"

import type { Skill } from "@vantaloom/contracts"

import { usableSkills } from "./usable-skills.ts"

const skill = (name: string, over: Partial<Skill> = {}) =>
  ({ name, description: `${name} desc`, enabled: true, error: "", shadowed: false, ...over }) as unknown as Skill

describe("the skills a message can name (H9)", () => {
  it("is the list the agent is told: no switched-off, broken or shadowed ones; a session skill wins its name", () => {
    const system = [skill("review"), skill("off", { enabled: false }), skill("broken", { error: "no description" }), skill("deploy")]
    const session = [skill("deploy", { description: "session deploy" }), skill("notes")]
    const got = usableSkills(system, session)
    assert.deepEqual(
      got.map((s) => `${s.name}:${s.description}`),
      ["deploy:session deploy", "notes:notes desc", "review:review desc"]
    )
  })
})
