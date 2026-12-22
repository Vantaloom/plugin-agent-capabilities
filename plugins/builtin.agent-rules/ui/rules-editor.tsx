// 规则插件（builtin.agent-rules）：
//   · 定制与扩展 → 规则：各智能体用户级全局说明文件（~/.vantaloom/AGENTS.md、~/.claude/CLAUDE.md、~/.claude/rules/*.md、
//     ~/.codex/AGENTS.md、~/.gemini/GEMINI.md），原地读取与保存（expected_revision 防并发覆盖）；
//   · 会话设置 → 规则：当前会话绑定工作区里的项目级规则文件（vantaloom.md、AGENTS.md、CLAUDE.md、.claude/CLAUDE.md、
//     CLAUDE.local.md、GEMINI.md），标出当前会话智能体实际生效哪一份。

import * as React from "react"
import type { RuleDocument } from "@vantaloom/contracts"
import {
  ChevronDownIcon,
  ChevronRightIcon,
  CopyIcon,
  FolderIcon,
  ListChecksIcon,
  Loader2Icon,
  RefreshCwIcon,
} from "lucide-react"

import { Button } from "@vantaloom/ui/components/button"
import { CodeEditor } from "@vantaloom/ui/components/code-editor"
import { toast } from "@vantaloom/ui/components/sonner"
import { copyTextToClipboard } from "@vantaloom/ui/lib/clipboard"
import { cn } from "@vantaloom/ui/lib/utils"
import { RuntimeBrandIcon } from "@vantaloom/plugin-sdk/plugins/acp/api"
import { Hint } from "@vantaloom/plugin-sdk/shared/hint"
import { useT } from "@vantaloom/plugin-sdk/shared/i18n"

import { commandMeta, errorText, useCapabilityNodeId } from "../../../ui/capability-rpc"
import { SectionEmpty, SourceSection } from "../../../ui/context-source-list"
import { NS } from "../../../ui/i18n"
import { useRulesRpc, useSessionRules, useSystemRules } from "./rules-rpc"

export function RulesSettingsPage() {
  const _t = useT(NS)
  const nodeId = useCapabilityNodeId()
  const rpc = useRulesRpc()
  const [state, reload] = useSystemRules()

  if (state.status === "loading") {
    return <p className="px-1 text-label text-muted-foreground">{_t("state.loading")}</p>
  }
  if (state.status === "error") {
    return (
      <div className="flex items-center justify-between gap-2 px-1">
        <p className="text-label text-destructive">{_t("state.loadFailed", { error: state.error })}</p>
        <Button type="button" size="xs" variant="outline" onClick={reload}>
          <RefreshCwIcon />
          {_t("rules.reload")}
        </Button>
      </div>
    )
  }
  if (state.data.rules.length === 0) {
    return (
      <SourceSection icon={<ListChecksIcon />} title={_t("level.system")}>
        <SectionEmpty title={_t("rules.noRules")} />
      </SourceSection>
    )
  }

  const expandAll = state.data.rules.length <= 4

  return (
    <div className="flex flex-col gap-4">
      {state.data.rules.map((doc) => (
        <RuleDocumentCard
          key={`${doc.agentKind}:${doc.path}`}
          doc={doc}
          mode="system"
          defaultExpanded={expandAll || doc.exists}
          onReload={reload}
          onSave={async (content, expectedRevision) => {
            const res = await rpc.saveSystemRule({
              meta: commandMeta("rule-sys-save", nodeId),
              agentKind: doc.agentKind,
              path: doc.path,
              content,
              expectedRevision,
            })
            return res.rule
          }}
        />
      ))}
    </div>
  )
}

export function RulesSessionPage({ conversationId }: { conversationId: string }) {
  const _t = useT(NS)
  const nodeId = useCapabilityNodeId(conversationId)
  const rpc = useRulesRpc(conversationId)
  const [state, reload] = useSessionRules(conversationId)

  if (state.status === "loading") {
    return <p className="px-1 text-label text-muted-foreground">{_t("state.loading")}</p>
  }
  if (state.status === "error") {
    return (
      <div className="flex items-center justify-between gap-2 px-1">
        <p className="text-label text-destructive">{_t("state.loadFailed", { error: state.error })}</p>
        <Button type="button" size="xs" variant="outline" onClick={reload}>
          <RefreshCwIcon />
          {_t("rules.reload")}
        </Button>
      </div>
    )
  }

  const { workspaceRoots, rules } = state.data
  if (workspaceRoots.length === 0) {
    return (
      <SourceSection icon={<ListChecksIcon />} title={_t("level.session")}>
        <SectionEmpty title={_t("rules.noWorkspace")} />
      </SourceSection>
    )
  }

  return (
    <div className="flex flex-col gap-4">
      {workspaceRoots.map((root) => {
        const rootRules = rules.filter((r) => r.workspaceRoot === root)
        const hasExistingActive = rootRules.some((r) => r.activeForSession && r.exists)
        const firstActivePath = rootRules.find((r) => r.activeForSession)?.path
        return (
          <div key={root} className="flex flex-col gap-3">
            {workspaceRoots.length > 1 ? (
              <div className="flex items-center gap-1.5 px-1 font-mono text-label text-muted-foreground">
                <FolderIcon className="size-3.5 shrink-0" />
                <span className="truncate">{root}</span>
              </div>
            ) : null}
            {rootRules.map((doc) => (
              <RuleDocumentCard
                key={doc.path}
                doc={doc}
                mode="session"
                defaultExpanded={
                  (doc.activeForSession && doc.exists) ||
                  (!hasExistingActive && doc.path === firstActivePath)
                }
                onReload={reload}
                onSave={async (content, expectedRevision) => {
                  const res = await rpc.saveSessionRule({
                    meta: commandMeta("rule-sess-save", nodeId),
                    conversationId,
                    path: doc.path,
                    content,
                    expectedRevision,
                  })
                  return res.rule
                }}
              />
            ))}
          </div>
        )
      })}
    </div>
  )
}

function RuleDocumentCard({
  doc,
  mode,
  defaultExpanded,
  onSave,
  onReload,
}: {
  doc: RuleDocument
  mode: "system" | "session"
  defaultExpanded: boolean
  onSave: (content: string, expectedRevision: string) => Promise<RuleDocument | undefined>
  onReload: () => void
}) {
  const _t = useT(NS)
  const [expanded, setExpanded] = React.useState(defaultExpanded)
  const [savedContent, setSavedContent] = React.useState(doc.content)
  const [draft, setDraft] = React.useState(doc.content)
  const [revision, setRevision] = React.useState(doc.revision)
  const [exists, setExists] = React.useState(doc.exists)
  const [saving, setSaving] = React.useState(false)
  const [conflict, setConflict] = React.useState(false)

  React.useEffect(() => {
    setSavedContent(doc.content)
    setDraft(doc.content)
    setRevision(doc.revision)
    setExists(doc.exists)
    setConflict(false)
  }, [doc.path, doc.revision, doc.content, doc.exists])

  const dirty = draft !== savedContent

  const handleSave = async () => {
    if (saving || !doc.writable) return
    setSaving(true)
    try {
      const updated = await onSave(draft, revision)
      if (updated) {
        setSavedContent(updated.content)
        setDraft(updated.content)
        setRevision(updated.revision)
        setExists(updated.exists)
      } else {
        setSavedContent(draft)
        setExists(true)
        onReload()
      }
      setConflict(false)
      toast.success(_t("rules.savedToast", { name: doc.name }))
    } catch (err) {
      const msg = errorText(err)
      toast.error(msg)
      if (/aborted|failed_precondition|revision/i.test(msg)) {
        setConflict(true)
      }
    } finally {
      setSaving(false)
    }
  }

  return (
    <section
      className={cn(
        "overflow-hidden rounded-xl border bg-background transition-colors duration-150",
        mode === "session" && doc.activeForSession ? "border-foreground/25" : "border-border"
      )}
    >
      <header className="flex h-11 items-center gap-2 px-3">
        <Hint label={_t(expanded ? "rules.collapseEdit" : "rules.expandEdit")} side="top">
          <button
            type="button"
            aria-expanded={expanded}
            onClick={() => setExpanded((v) => !v)}
            className="flex min-w-0 flex-1 items-center gap-2 rounded-md px-1 py-1 text-left outline-none hover:bg-muted/50 focus-visible:ring-1 focus-visible:ring-ring"
          >
            {expanded ? (
              <ChevronDownIcon className="size-4 shrink-0 text-muted-foreground" />
            ) : (
              <ChevronRightIcon className="size-4 shrink-0 text-muted-foreground" />
            )}
            <RuntimeBrandIcon runtimeId={doc.agentKind} className="size-4 shrink-0" />
            {mode === "system" ? (
              <span className="shrink-0 text-body font-semibold text-foreground">{doc.agentName}</span>
            ) : null}
            <span
              className={cn(
                "truncate font-mono",
                mode === "system" ? "text-label text-muted-foreground" : "text-body font-semibold text-foreground"
              )}
            >
              {doc.name}
            </span>
          </button>
        </Hint>

        {mode === "session" && doc.activeForSession ? (
          <span className="shrink-0 rounded-md bg-muted px-2 py-0.5 text-caption font-medium text-foreground">
            {_t("rules.activeForSession")}
          </span>
        ) : null}

        {!exists ? (
          <span className="shrink-0 text-caption text-muted-foreground">{_t("rules.notCreated")}</span>
        ) : null}

        {conflict ? (
          <Button type="button" size="xs" variant="outline" onClick={onReload}>
            <RefreshCwIcon />
            {_t("rules.reload")}
          </Button>
        ) : null}

        {dirty ? (
          <>
            <Button
              type="button"
              size="xs"
              variant="ghost"
              disabled={saving}
              onClick={() => {
                setDraft(savedContent)
                setConflict(false)
              }}
            >
              {_t("action.revert")}
            </Button>
            <Button type="button" size="xs" disabled={saving || !doc.writable} onClick={() => void handleSave()}>
              {saving ? <Loader2Icon className="animate-spin" /> : null}
              {_t("action.save")}
            </Button>
          </>
        ) : null}

        {doc.path ? (
          <Hint label={doc.path} side="top">
            <Button
              type="button"
              size="icon-xs"
              variant="ghost"
              aria-label={_t("copyPath")}
              onClick={() => void copyTextToClipboard(doc.path)}
            >
              <CopyIcon />
            </Button>
          </Hint>
        ) : null}
      </header>

      {expanded ? (
        <div className="border-t border-border p-3">
          <CodeEditor
            value={draft}
            readOnly={!doc.writable}
            onChange={setDraft}
            language="markdown"
            minRows={8}
            maxRows={20}
            placeholder={_t("rules.placeholder")}
            aria-label={`${doc.agentName} ${doc.name}`}
          />
        </div>
      ) : null}
    </section>
  )
}
