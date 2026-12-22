import * as React from "react"
import { McpTransport } from "@vantaloom/contracts"
import { Loader2Icon } from "lucide-react"

import { Button } from "@vantaloom/ui/components/button"
import { CodeEditor } from "@vantaloom/ui/components/code-editor"
import { Input } from "@vantaloom/ui/components/input"
import { toast } from "@vantaloom/ui/components/sonner"
import { cn } from "@vantaloom/ui/lib/utils"
import { useT } from "@vantaloom/plugin-sdk/shared/i18n"

import { errorText } from "../../../ui/capability-rpc"
import { NS } from "../../../ui/i18n"
import { parseKeyValueLines } from "./mcp-form-parse"

export function McpSecretsForm({
  missingEnvKeys,
  missingHeaderKeys,
  onSubmit,
  onCancel,
}: {
  missingEnvKeys: readonly string[]
  missingHeaderKeys: readonly string[]
  onSubmit: (env: Record<string, string>, headers: Record<string, string>) => Promise<void>
  onCancel: () => void
}) {
  const _t = useT(NS)
  const [envDraft, setEnvDraft] = React.useState<Record<string, string>>({})
  const [headerDraft, setHeaderDraft] = React.useState<Record<string, string>>({})
  const [busy, setBusy] = React.useState(false)

  const allFilled =
    missingEnvKeys.every((k) => Boolean(envDraft[k]?.trim())) &&
    missingHeaderKeys.every((k) => Boolean(headerDraft[k]?.trim()))

  return (
    <div className="flex flex-col gap-2 border-t border-border/60 bg-muted/20 px-4 py-3">
      {missingEnvKeys.map((key) => (
        <div key={`env:${key}`} className="flex items-center gap-3">
          <span className="w-44 shrink-0 truncate font-mono text-label text-muted-foreground">
            {_t("mcp.secretsEnvLabel", { key })}
          </span>
          <Input
            type="password"
            value={envDraft[key] ?? ""}
            onChange={(e) => setEnvDraft((prev) => ({ ...prev, [key]: e.target.value }))}
            placeholder={_t("mcp.secretsPlaceholder")}
            aria-label={_t("mcp.secretsEnvLabel", { key })}
            className="h-8 flex-1 font-mono text-label"
          />
        </div>
      ))}
      {missingHeaderKeys.map((key) => (
        <div key={`hdr:${key}`} className="flex items-center gap-3">
          <span className="w-44 shrink-0 truncate font-mono text-label text-muted-foreground">
            {_t("mcp.secretsHeaderLabel", { key })}
          </span>
          <Input
            type="password"
            value={headerDraft[key] ?? ""}
            onChange={(e) => setHeaderDraft((prev) => ({ ...prev, [key]: e.target.value }))}
            placeholder={_t("mcp.secretsPlaceholder")}
            aria-label={_t("mcp.secretsHeaderLabel", { key })}
            className="h-8 flex-1 font-mono text-label"
          />
        </div>
      ))}
      <div className="flex justify-end gap-2">
        <Button type="button" size="xs" variant="ghost" disabled={busy} onClick={onCancel}>
          {_t("action.cancel")}
        </Button>
        <Button
          type="button"
          size="xs"
          disabled={!allFilled || busy}
          onClick={() => {
            setBusy(true)
            const cleanEnv: Record<string, string> = {}
            for (const k of missingEnvKeys) cleanEnv[k] = (envDraft[k] ?? "").trim()
            const cleanHeaders: Record<string, string> = {}
            for (const k of missingHeaderKeys) cleanHeaders[k] = (headerDraft[k] ?? "").trim()
            void onSubmit(cleanEnv, cleanHeaders)
              .catch((err: unknown) => void toast.error(errorText(err)))
              .finally(() => setBusy(false))
          }}
        >
          {busy ? <Loader2Icon className="animate-spin" /> : null}
          {_t("mcp.saveSecrets")}
        </Button>
      </div>
    </div>
  )
}

export type NewMcpServerInput = {
  name: string
  transport: McpTransport
  command: string
  args: string[]
  env: Record<string, string>
  url: string
  headers: Record<string, string>
}

const TRANSPORTS = [McpTransport.STDIO, McpTransport.HTTP] as const

export function AddMcpServerForm({
  onAdd,
  onCancel,
}: {
  onAdd: (config: NewMcpServerInput) => Promise<void>
  onCancel: () => void
}) {
  const _t = useT(NS)
  const [name, setName] = React.useState("")
  const [transport, setTransport] = React.useState<McpTransport>(McpTransport.STDIO)
  const [command, setCommand] = React.useState("")
  const [args, setArgs] = React.useState("")
  const [env, setEnv] = React.useState("")
  const [url, setUrl] = React.useState("")
  const [headers, setHeaders] = React.useState("")
  const [busy, setBusy] = React.useState(false)
  const stdio = transport === McpTransport.STDIO
  const ready = name.trim() !== "" && (stdio ? command.trim() !== "" : url.trim() !== "") && !busy

  const submit = () => {
    const envPairs = parseKeyValueLines(env, "=")
    const headerPairs = parseKeyValueLines(headers, ":")
    if (!envPairs.ok || !headerPairs.ok) {
      toast.error(_t("mcp.badLine", { line: envPairs.ok ? (headerPairs.ok ? "" : headerPairs.line) : envPairs.line }))
      return
    }
    setBusy(true)
    void onAdd({
      name: name.trim(),
      transport,
      command: stdio ? command.trim() : "",
      args: stdio ? args.split(/\r?\n/).map((a) => a.trim()).filter(Boolean) : [],
      env: stdio ? envPairs.pairs : {},
      url: stdio ? "" : url.trim(),
      headers: stdio ? {} : headerPairs.pairs,
    }).finally(() => setBusy(false))
  }

  return (
    <div className="flex flex-col gap-2 border-t border-border px-4 py-3">
      <div className="flex gap-2">
        <Input
          value={name}
          onChange={(e) => setName(e.target.value)}
          placeholder={_t("mcp.name")}
          aria-label={_t("mcp.name")}
          className="h-8 w-48 font-mono text-label"
        />
        <div className="inline-flex items-center rounded-lg border border-border bg-muted/50 p-0.5">
          {TRANSPORTS.map((tr) => (
            <button
              key={tr}
              type="button"
              aria-pressed={transport === tr}
              onClick={() => setTransport(tr)}
              className={cn(
                "h-7 rounded-md px-3 text-label transition-colors duration-150",
                transport === tr ? "bg-background text-foreground shadow-xs" : "text-muted-foreground hover:text-foreground"
              )}
            >
              {_t(tr === McpTransport.STDIO ? "mcp.stdio" : "mcp.http")}
            </button>
          ))}
        </div>
      </div>
      {stdio ? (
        <>
          <Input
            value={command}
            onChange={(e) => setCommand(e.target.value)}
            placeholder={_t("mcp.command")}
            aria-label={_t("mcp.command")}
            className="h-8 font-mono text-label"
          />
          <div className="flex items-start gap-2">
            <CodeEditor
              value={args}
              onChange={setArgs}
              language="text"
              minRows={4}
              maxRows={10}
              placeholder={_t("mcp.args")}
              aria-label={_t("mcp.args")}
              className="flex-1"
            />
            <CodeEditor
              value={env}
              onChange={setEnv}
              language="properties"
              minRows={4}
              maxRows={10}
              placeholder={_t("mcp.env")}
              aria-label={_t("mcp.env")}
              className="flex-1"
            />
          </div>
        </>
      ) : (
        <>
          <Input
            value={url}
            onChange={(e) => setUrl(e.target.value)}
            placeholder={_t("mcp.url")}
            aria-label={_t("mcp.url")}
            className="h-8 font-mono text-label"
          />
          <CodeEditor
            value={headers}
            onChange={setHeaders}
            language="properties"
            minRows={4}
            maxRows={10}
            placeholder={_t("mcp.headers")}
            aria-label={_t("mcp.headers")}
          />
        </>
      )}
      <div className="flex justify-end gap-2">
        <Button type="button" size="sm" variant="ghost" onClick={onCancel} disabled={busy}>
          {_t("action.cancel")}
        </Button>
        <Button type="button" size="sm" disabled={!ready} onClick={submit}>
          {busy ? <Loader2Icon className="animate-spin" /> : null}
          {_t(busy ? "mcp.starting" : "action.add")}
        </Button>
      </div>
    </div>
  )
}
