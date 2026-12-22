// 技能的取数。

import { AgentSkillsService, type ListSkillsResponse } from "@vantaloom/contracts"

import { commandMeta, type Remote, useCapabilityClient, useCapabilityNodeId, useRemote } from "../../../ui/capability-rpc"

export const useSkillsRpc = (conversationId?: string) => useCapabilityClient(AgentSkillsService, conversationId)

export function useSkillList(conversationId?: string): [Remote<ListSkillsResponse>, () => void] {
  const nodeId = useCapabilityNodeId(conversationId)
  const rpc = useSkillsRpc(conversationId)
  return useRemote(
    () => rpc.listSkills({ meta: commandMeta("skills", nodeId), conversationId: conversationId ?? "" }),
    [rpc, nodeId, conversationId]
  )
}
