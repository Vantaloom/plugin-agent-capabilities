import type { SessionMcpServerStatus } from "@vantaloom/contracts"
import { ServerIcon } from "lucide-react"

import { cn } from "@vantaloom/ui/lib/utils"
import { Hint } from "@vantaloom/plugin-sdk/shared/hint"
import { useT } from "@vantaloom/plugin-sdk/shared/i18n"

import { SectionEmpty, SourceBadges, SourceSection } from "../../../ui/context-source-list"
import { useSessionContext } from "../../../ui/context-sources"
import { NS } from "../../../ui/i18n"

export function SessionMcpStatusSection({ conversationId }: { conversationId: string }) {
  const _t = useT(NS)
  const state = useSessionContext(conversationId)

  if (state.status === "loading") {
    return <p className="px-1 text-label text-muted-foreground">{_t("state.loading")}</p>
  }
  if (state.status === "error") {
    return <p className="px-1 text-label text-destructive">{_t("state.loadFailed", { error: state.error })}</p>
  }

  const servers = state.data.mcpServers
  return (
    <SourceSection icon={<ServerIcon />} title={_t("mcp.sessionStatusTitle")} count={servers.length}>
      {servers.length === 0 ? (
        <SectionEmpty title={_t("state.noServers")} />
      ) : (
        <ul>
          {servers.map((srv) => (
            <SessionMcpStatusRow key={`${srv.manager}:${srv.name}`} server={srv} />
          ))}
        </ul>
      )}
    </SourceSection>
  )
}

function SessionMcpStatusRow({ server }: { server: SessionMcpServerStatus }) {
  const _t = useT(NS)
  const failed = server.status === "failed"
  const needsSecrets = server.status === "needs_secrets"
  const connected = server.status === "connected"
  const secondary = server.error || server.detail

  const statusText = connected
    ? server.toolCount > 0
      ? _t("mcp.sessionState.connectedTools", { count: server.toolCount })
      : _t("mcp.sessionState.connected")
    : needsSecrets
      ? _t("mcp.sessionState.needsSecrets")
      : failed
        ? _t("mcp.sessionState.failed")
        : server.status === "pending"
          ? _t("mcp.sessionState.pending")
          : server.status === "disabled"
            ? _t("mcp.sessionState.disabled")
            : _t("mcp.sessionState.idle")

  return (
    <li className="flex min-h-10 items-center gap-3 border-b border-border/60 px-4 py-1.5 text-label last:border-b-0">
      <span className="max-w-48 shrink-0 truncate font-mono text-foreground">{server.name}</span>
      <SourceBadges source={server.source || server.manager} />
      {secondary ? (
        <Hint label={secondary} side="top">
          <span className={cn("min-w-0 flex-1 truncate font-mono contain-inline-size", failed ? "text-destructive" : "text-muted-foreground")}>
            {secondary}
          </span>
        </Hint>
      ) : (
        <span className="flex-1" />
      )}
      <span
        className={cn(
          "shrink-0 tabular-nums",
          connected
            ? "text-success-ink"
            : needsSecrets
              ? "text-warning-ink"
              : failed
                ? "text-destructive"
                : "text-muted-foreground"
        )}
      >
        {statusText}
      </span>
    </li>
  )
}
