// 规则的取数。

import { AgentRulesService, type ListSessionRulesResponse, type ListSystemRulesResponse } from "@vantaloom/contracts"

import { commandMeta, type Remote, useCapabilityClient, useCapabilityNodeId, useRemote } from "../../../ui/capability-rpc"

export const useRulesRpc = (conversationId?: string) => useCapabilityClient(AgentRulesService, conversationId)

export function useSystemRules(): [Remote<ListSystemRulesResponse>, () => void] {
  const nodeId = useCapabilityNodeId()
  const rpc = useRulesRpc()
  return useRemote(() => rpc.listSystemRules({ meta: commandMeta("rules-sys", nodeId) }), [rpc, nodeId])
}

export function useSessionRules(conversationId: string): [Remote<ListSessionRulesResponse>, () => void] {
  const nodeId = useCapabilityNodeId(conversationId)
  const rpc = useRulesRpc(conversationId)
  return useRemote(
    () => rpc.listSessionRules({ meta: commandMeta("rules-sess", nodeId), conversationId }),
    [rpc, nodeId, conversationId]
  )
}
