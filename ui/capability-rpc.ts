// 技能、规则、记忆、MCP 四个插件共用的取数办法：连到哪台机器、怎么读、读到哪一步。

import * as React from "react"
import { create } from "@bufbuild/protobuf"
import type { DescService } from "@bufbuild/protobuf"
import { CommandMetaSchema, QosTier } from "@vantaloom/contracts"
import { useWorkbench } from "@vantaloom/workbench-kernel"

import { useConversationList } from "@vantaloom/plugin-sdk/plugins/conversation-data/api"

export function commandMeta(prefix: string, nodeId = "local") {
  return create(CommandMetaSchema, {
    commandId: `${prefix}-${Date.now()}`,
    qos: QosTier.P1_CONTROL,
    targetNodeId: nodeId || "local",
  })
}

export function errorText(err: unknown): string {
  return err instanceof Error ? err.message : String(err)
}

/**
 * 解析当前能力操作的目标节点：
 * - 会话级（有 `conversationId`）：跟随会话所在的 `record.machine`；
 * - 系统级（无 `conversationId`）：跟随当前 `SettingsWindow` 机器作用域 `ctx.backend.nodeId`（默认 `"local"`）。
 */
export function useCapabilityNodeId(conversationId?: string): string {
  const ctx = useWorkbench()
  const list = useConversationList()
  return React.useMemo(() => {
    if (conversationId) {
      const hit = list.find((c) => c.id === conversationId) ?? ctx.conversations?.get?.(conversationId)?.record
      return ctx.backend.normalizeNodeId(hit?.machine)
    }
    return ctx.backend.nodeId || "local"
  }, [conversationId, ctx, list])
}

export function useCapabilityClient<S extends DescService>(service: S, conversationId?: string) {
  const ctx = useWorkbench()
  const nodeId = useCapabilityNodeId(conversationId)
  return React.useMemo(() => ctx.backend.forNode(nodeId).transport.client(service), [ctx, nodeId, service])
}

export type Remote<T> = { status: "loading" } | { status: "error"; error: string } | { status: "ready"; data: T }

/** 一个范围（系统级 / 本会话）那一节拿到的东西。 */
export interface ScopeSectionProps<T> {
  scope: "system" | "session"
  conversationId?: string
  list: Remote<T>
  reload: () => void
  /** 标题后面的状态词（官方订阅会话不加载）。 */
  tag?: string
}

/** 读一份远端数据，附带重读。 */
export function useRemote<T>(load: () => Promise<T>, deps: React.DependencyList): [Remote<T>, () => void] {
  const [state, setState] = React.useState<Remote<T>>({ status: "loading" })
  const [tick, setTick] = React.useState(0)
  React.useEffect(() => {
    let live = true
    setState({ status: "loading" })
    load()
      .then((data) => live && setState({ status: "ready", data }))
      .catch((err: unknown) => live && setState({ status: "error", error: errorText(err) }))
    return () => {
      live = false
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [...deps, tick])
  const reload = React.useCallback(() => setTick((n) => n + 1), [])
  return [state, reload]
}
