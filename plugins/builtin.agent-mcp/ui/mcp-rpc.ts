// MCP 服务的取数。

import { AgentMcpService, type ListMcpServersResponse } from "@vantaloom/contracts"

import { commandMeta, type Remote, useCapabilityClient, useCapabilityNodeId, useRemote } from "../../../ui/capability-rpc"

export const useMcpRpc = (conversationId?: string) => useCapabilityClient(AgentMcpService, conversationId)

export function useMcpServerList(conversationId?: string): [Remote<ListMcpServersResponse>, () => void] {
  const nodeId = useCapabilityNodeId(conversationId)
  const rpc = useMcpRpc(conversationId)
  return useRemote(
    () => rpc.listMcpServers({ meta: commandMeta("mcp", nodeId), conversationId: conversationId ?? "" }),
    [rpc, nodeId, conversationId]
  )
}
