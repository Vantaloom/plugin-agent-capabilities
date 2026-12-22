// Vantaloom 统一管理的 MCP 服务（系统级 / 本会话）：
//   · 系统级含 Vantaloom 自管 MCP 与已开启同步的各外部智能体用户级 MCP（标来源；含明文密值的外部项先剥离为 NEEDS_SECRETS，
//     在 Vantaloom 内补填密钥后启动，不改写外部配置文件）；
//   · 会话级仅管本会话专属 MCP，另列本会话内各 MCP 服务的实际连接状态（Vantaloom 聚合器 + CC / Codex 实时上报）。

import * as React from "react"
import {
  type ListMcpServersResponse,
  McpScope,
  type McpServer,
  McpServerState,
  McpTransport,
} from "@vantaloom/contracts"
import { CopyIcon, KeyRoundIcon, PlusIcon, ServerIcon, Trash2Icon } from "lucide-react"

import { Button } from "@vantaloom/ui/components/button"
import { toast } from "@vantaloom/ui/components/sonner"
import { Switch } from "@vantaloom/ui/components/switch"
import { copyTextToClipboard } from "@vantaloom/ui/lib/clipboard"
import { cn } from "@vantaloom/ui/lib/utils"
import { Hint } from "@vantaloom/plugin-sdk/shared/hint"
import { useT } from "@vantaloom/plugin-sdk/shared/i18n"

import { commandMeta, errorText, type ScopeSectionProps, useCapabilityNodeId } from "../../../ui/capability-rpc"
import { SectionEmpty, SourceBadges, SourceSection } from "../../../ui/context-source-list"
import { NS } from "../../../ui/i18n"
import { AddMcpServerForm, McpSecretsForm } from "./mcp-forms"
import { useMcpRpc } from "./mcp-rpc"

export function McpScopeSection({ scope, conversationId, list, reload, tag }: ScopeSectionProps<ListMcpServersResponse>) {
  const _t = useT(NS)
  const nodeId = useCapabilityNodeId(conversationId)
  const rpc = useMcpRpc(conversationId)
  const [adding, setAdding] = React.useState(false)
  const target = { scope: scope === "system" ? McpScope.SYSTEM : McpScope.SESSION, conversationId: conversationId ?? "" }
  const servers = list.status === "ready" ? (scope === "system" ? list.data.system : list.data.session) : []

  const run = (p: Promise<unknown>) =>
    p.then(reload).catch((err: unknown) => {
      toast.error(errorText(err))
      reload()
    })

  return (
    <SourceSection
      icon={<ServerIcon />}
      title={_t(scope === "system" ? "level.system" : "level.session")}
      tag={tag}
      count={list.status === "ready" ? servers.length : undefined}
      actions={
        <Hint label={_t("mcp.add")} side="top">
          <Button type="button" size="icon-xs" variant="ghost" aria-label={_t("mcp.add")} onClick={() => setAdding((v) => !v)}>
            <PlusIcon />
          </Button>
        </Hint>
      }
    >
      {list.status === "loading" ? (
        <p className="px-4 py-3 text-label text-muted-foreground">{_t("state.loading")}</p>
      ) : list.status === "error" ? (
        <p className="px-4 py-3 text-label text-destructive">{_t("state.loadFailed", { error: list.error })}</p>
      ) : servers.length === 0 && !adding ? (
        <SectionEmpty title={_t("state.noServers")} />
      ) : (
        <ul>
          {servers.map((srv) => (
            <McpServerRow
              key={srv.name}
              server={srv}
              showSource={scope === "system"}
              onToggle={(enabled) => void run(rpc.setMcpServerEnabled({ meta: commandMeta("mcp-enable", nodeId), ...target, name: srv.name, enabled }))}
              onDelete={() => void run(rpc.removeMcpServer({ meta: commandMeta("mcp-remove", nodeId), ...target, name: srv.name }))}
              onSaveSecrets={async (env, headers) => {
                await rpc.setMcpServerSecrets({
                  meta: commandMeta("mcp-secrets", nodeId),
                  name: srv.name,
                  env,
                  headers,
                })
                toast.success(_t("mcp.secretsSavedToast", { name: srv.name }))
                reload()
              }}
            />
          ))}
        </ul>
      )}
      {adding ? (
        <AddMcpServerForm
          onCancel={() => setAdding(false)}
          onAdd={(config) =>
            rpc
              .addMcpServer({ meta: commandMeta("mcp-add", nodeId), ...target, config })
              .then(() => {
                setAdding(false)
                reload()
              })
              .catch((err: unknown) => void toast.error(errorText(err)))
          }
        />
      ) : null}
    </SourceSection>
  )
}

function launchLine(srv: McpServer): string {
  if (srv.transport === McpTransport.HTTP) return srv.url
  return [srv.command, ...srv.args].join(" ")
}

function McpServerRow({
  server,
  showSource,
  onToggle,
  onDelete,
  onSaveSecrets,
}: {
  server: McpServer
  showSource: boolean
  onToggle: (enabled: boolean) => void
  onDelete: () => void
  onSaveSecrets: (env: Record<string, string>, headers: Record<string, string>) => Promise<void>
}) {
  const _t = useT(NS)
  const [editingSecrets, setEditingSecrets] = React.useState(false)
  const failed = server.state === McpServerState.FAILED
  const needsSecrets =
    server.state === McpServerState.NEEDS_SECRETS ||
    server.missingEnvKeys.length > 0 ||
    server.missingHeaderKeys.length > 0
  const secondary = failed ? server.error : launchLine(server)

  const state =
    server.state === McpServerState.RUNNING
      ? _t("mcp.state.running", { count: server.tools.length })
      : server.state === McpServerState.NEEDS_SECRETS
        ? _t("mcp.state.needsSecrets")
        : server.state === McpServerState.FAILED
          ? _t("mcp.state.failed")
          : server.state === McpServerState.DISABLED
            ? ""
            : _t("mcp.state.idle")

  const toolNames = server.tools.map((t) => t.exposedName || t.name).join("\n")

  return (
    <li className="border-b border-border/60 last:border-b-0">
      <div className="flex min-h-10 items-center gap-3 px-4 py-1.5 text-label">
        <Hint label={server.sourcePath || secondary} side="top">
          <span className="max-w-48 shrink-0 truncate font-mono text-foreground">{server.name}</span>
        </Hint>
        {showSource ? <SourceBadges source={server.source} sources={server.sources} /> : null}
        <Hint label={secondary} side="top">
          <span className={cn("min-w-0 flex-1 truncate font-mono contain-inline-size", failed ? "text-destructive" : "text-muted-foreground")}>
            {secondary}
          </span>
        </Hint>
        {server.shadowed ? <span className="shrink-0 text-muted-foreground">{_t("tag.shadowed")}</span> : null}
        {state ? (
          toolNames ? (
            <Hint label={toolNames} side="top">
              <span className="shrink-0 tabular-nums text-success-ink">{state}</span>
            </Hint>
          ) : (
            <span
              className={cn(
                "shrink-0",
                failed
                  ? "text-destructive"
                  : server.state === McpServerState.NEEDS_SECRETS
                    ? "text-warning-ink"
                    : "text-muted-foreground"
              )}
            >
              {state}
            </span>
          )
        ) : null}
        {needsSecrets ? (
          <Button
            type="button"
            size="xs"
            variant="outline"
            onClick={() => setEditingSecrets((v) => !v)}
          >
            <KeyRoundIcon />
            {_t("mcp.fillSecrets")}
          </Button>
        ) : null}
        <Switch checked={server.enabled} onCheckedChange={onToggle} aria-label={_t("toggle.enabled")} />
        {server.readOnly ? (
          server.sourcePath ? (
            <Hint label={_t("copyPath")} side="top">
              <Button
                type="button"
                size="icon-xs"
                variant="ghost"
                aria-label={_t("copyPath")}
                onClick={() => void copyTextToClipboard(server.sourcePath)}
              >
                <CopyIcon />
              </Button>
            </Hint>
          ) : (
            <span className="size-6 shrink-0" />
          )
        ) : (
          <Hint label={_t("action.delete")} side="top">
            <Button type="button" size="icon-xs" variant="ghost" aria-label={_t("action.delete")} onClick={onDelete}>
              <Trash2Icon />
            </Button>
          </Hint>
        )}
      </div>

      {editingSecrets ? (
        <McpSecretsForm
          missingEnvKeys={server.missingEnvKeys}
          missingHeaderKeys={server.missingHeaderKeys}
          onCancel={() => setEditingSecrets(false)}
          onSubmit={async (env, headers) => {
            await onSaveSecrets(env, headers)
            setEditingSecrets(false)
          }}
        />
      ) : null}
    </li>
  )
}
