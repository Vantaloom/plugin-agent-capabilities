// 记忆的取数。

import * as React from "react"
import { AcpHostService, AgentMemoryService, type ListMemoriesResponse, type ListProjectAutoMemoriesResponse, MemoryScope } from "@vantaloom/contracts"
import { useWorkbench } from "@vantaloom/workbench-kernel"

import { commandMeta, type Remote, useCapabilityClient, useCapabilityNodeId, useRemote } from "../../../ui/capability-rpc"

export const useMemoryRpc = (conversationId?: string) => useCapabilityClient(AgentMemoryService, conversationId)

export function useMemoryList(
  scope: "system" | "session",
  key: { agentKind?: string; conversationId?: string }
): [Remote<ListMemoriesResponse>, () => void] {
  const nodeId = useCapabilityNodeId(key.conversationId)
  const rpc = useMemoryRpc(key.conversationId)
  return useRemote(
    () =>
      rpc.listMemories({
        meta: commandMeta("memory", nodeId),
        scope: scope === "system" ? MemoryScope.SYSTEM : MemoryScope.SESSION,
        agentKind: key.agentKind ?? "",
        conversationId: key.conversationId ?? "",
      }),
    [rpc, nodeId, scope, key.agentKind, key.conversationId]
  )
}

export function useProjectAutoMemories(conversationId: string): Remote<ListProjectAutoMemoriesResponse> {
  const nodeId = useCapabilityNodeId(conversationId)
  const rpc = useMemoryRpc(conversationId)
  return useRemote(
    () => rpc.listProjectAutoMemories({ meta: commandMeta("memory-auto", nodeId), conversationId }),
    [rpc, nodeId, conversationId]
  )[0]
}

export interface AgentKind {
  id: string
  name: string
}

/** 各种智能体（基础运行时，不含派生的自定义智能体），按它们自己的顺序：系统级记忆按它们分。 */
export function useAgentKinds(): Remote<AgentKind[]> {
  const ctx = useWorkbench()
  const rpc = React.useMemo(() => ctx.backend.transport.client(AcpHostService), [ctx])
  return useRemote(
    () =>
      rpc.listAgentRuntimes({}).then((res) =>
        res.runtimes
          .filter((r) => !r.isDerivedProfile)
          .sort((a, b) => (a.sortOrder || 999) - (b.sortOrder || 999))
          .map((r) => ({ id: r.id, name: r.name || r.id }))
      ),
    [rpc]
  )[0]
}
