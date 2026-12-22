// 会话设置里的上下文检视数据（acp-host InspectSession）：
//   · skills / memory：这个会话的智能体自报已加载的技能与记忆（报不了的是「未报告」，不是「没有」）；
//   · mcpServers：这个会话的 MCP 服务连接状态（Vantaloom 聚合器管理 + 智能体子进程实时回报）。

import * as React from "react"
import { create } from "@bufbuild/protobuf"
import {
  AcpHostService,
  type AgentContextSource,
  AgentTrackMode,
  CommandMetaSchema,
  InspectSessionRequestSchema,
  QosTier,
  type SessionContextList,
  type SessionMcpServerStatus,
} from "@vantaloom/contracts"
import { useWorkbench } from "@vantaloom/workbench-kernel"
import { useConversation } from "@vantaloom/plugin-sdk/plugins/conversation-data/api"

export type SourceKind = "skill" | "instructions" | "memory" | "mcp"

function meta(prefix: string, nodeId = "local") {
  return create(CommandMetaSchema, {
    commandId: `${prefix}-${Date.now()}`,
    qos: QosTier.P1_CONTROL,
    targetNodeId: nodeId || "local",
  })
}

function errorText(err: unknown): string {
  return err instanceof Error ? err.message : String(err)
}

function useAcpHost(nodeId: string) {
  const ctx = useWorkbench()
  return React.useMemo(() => ctx.backend.forNode(nodeId).transport.client(AcpHostService), [ctx, nodeId])
}

export type Loaded<T> = { status: "loading" } | { status: "error"; error: string } | { status: "ready"; data: T }

export interface SessionContext {
  connected: boolean
  skills?: SessionContextList
  memory?: SessionContextList
  mcpServers: readonly SessionMcpServerStatus[]
}

/** 这个会话的智能体报告加载的技能、记忆与 MCP 连接状态。 */
export function useSessionContext(conversationId: string): Loaded<SessionContext> {
  const ctx = useWorkbench()
  const machine = useConversation(conversationId).record.machine
  const nodeId = ctx.backend.normalizeNodeId(machine)
  const rpc = useAcpHost(nodeId)
  const [state, setState] = React.useState<Loaded<SessionContext>>({ status: "loading" })
  React.useEffect(() => {
    let live = true
    setState({ status: "loading" })
    rpc
      .inspectSession(create(InspectSessionRequestSchema, { meta: meta("inspect", nodeId), conversationId }))
      .then(
        (res) =>
          live &&
          setState({
            status: "ready",
            data: {
              connected: res.connected,
              skills: res.skills,
              memory: res.memory,
              mcpServers: res.mcpServers ?? [],
            },
          })
      )
      .catch((err: unknown) => live && setState({ status: "error", error: errorText(err) }))
    return () => {
      live = false
    }
  }, [rpc, nodeId, conversationId])
  return state
}

export function sourcesOfKind(sources: readonly AgentContextSource[], kinds: readonly SourceKind[]): AgentContextSource[] {
  return sources
    .filter((s) => (kinds as readonly string[]).includes(s.kind))
    .sort((a, b) => kinds.indexOf(a.kind as SourceKind) - kinds.indexOf(b.kind as SourceKind))
}

export type TrackModeKey = "official" | "direct" | "custom"

const TRACK_KEYS: Partial<Record<AgentTrackMode, TrackModeKey>> = {
  [AgentTrackMode.OFFICIAL_SUBSCRIPTION]: "official",
  [AgentTrackMode.DIRECT_ENDPOINT]: "direct",
  [AgentTrackMode.CUSTOM_GATEWAY]: "custom",
}

/** 只在部分连接模式下读得到时返回那几个模式；处处读得到（或会话检视里没有模式）返回空。 */
export function limitedModes(modes: readonly AgentTrackMode[]): TrackModeKey[] {
  const keys = modes.map((m) => TRACK_KEYS[m]).filter((k): k is TrackModeKey => Boolean(k))
  return keys.length === 0 || keys.length >= 3 ? [] : keys
}
