// MCP 服务的界面：系统级服务的设置页，会话设置里是本会话的服务和连接状态。

import { ServerIcon } from "lucide-react"

import { capabilityPlugin } from "../../../ui/capability-plugin"
import { McpScopeSection } from "./mcp-manager"
import { useMcpServerList } from "./mcp-rpc"
import { SessionMcpStatusSection } from "./mcp-session-status"

function SettingsPage() {
  const [list, reload] = useMcpServerList()
  return <McpScopeSection scope="system" list={list} reload={reload} />
}

function SessionPage({ conversationId }: { conversationId: string }) {
  const [list, reload] = useMcpServerList(conversationId)
  return (
    <div className="flex flex-col gap-4">
      <McpScopeSection scope="session" conversationId={conversationId} list={list} reload={reload} />
      <SessionMcpStatusSection conversationId={conversationId} />
    </div>
  )
}

export const { inject, apply } = capabilityPlugin({
  id: "mcp",
  icon: ServerIcon,
  order: 4,
  page: () => <SettingsPage />,
  sessionPage: { order: 40, render: ({ conversationId }) => <SessionPage conversationId={conversationId} /> },
})
