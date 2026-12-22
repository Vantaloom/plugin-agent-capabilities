// Vantaloom 的记忆（H10，照 Claude Code：一条一个文件）：一节一份——某个智能体的系统级记忆（它所有会话共用），或这个会话的
// 记忆。列出每条的名字、类型、一句话描述；点一条就地改（名字、描述、类型、内容），可新建、删除。改动下一条用户消息时进
// 相关会话（非官方订阅）。

import * as React from "react"
import { type ListMemoriesResponse, type MemoryEntry, MemoryScope, MemoryType, type ProjectAutoMemoryGroup } from "@vantaloom/contracts"
import { BrainIcon, ChevronDownIcon, ChevronRightIcon, CopyIcon, PlusIcon, Trash2Icon } from "lucide-react"

import { Button } from "@vantaloom/ui/components/button"
import { CodeEditor } from "@vantaloom/ui/components/code-editor"
import { Input } from "@vantaloom/ui/components/input"
import { OptionSelect } from "@vantaloom/ui/components/option-select"
import { toast } from "@vantaloom/ui/components/sonner"
import { copyTextToClipboard } from "@vantaloom/ui/lib/clipboard"
import { Hint } from "@vantaloom/plugin-sdk/shared/hint"
import { useT } from "@vantaloom/plugin-sdk/shared/i18n"

import { commandMeta, errorText, type Remote, useCapabilityNodeId } from "../../../ui/capability-rpc"
import { SectionEmpty, SourceBadges, SourceSection } from "../../../ui/context-source-list"
import { NS } from "../../../ui/i18n"
import { useMemoryRpc, useProjectAutoMemories } from "./memory-rpc"

const TYPES: MemoryType[] = [MemoryType.USER, MemoryType.FEEDBACK, MemoryType.PROJECT, MemoryType.REFERENCE]

/** 类型的词条键（memory.type.user …）。 */
export function memoryTypeKey(type: MemoryType): string {
  switch (type) {
    case MemoryType.USER:
      return "memory.type.user"
    case MemoryType.FEEDBACK:
      return "memory.type.feedback"
    case MemoryType.PROJECT:
      return "memory.type.project"
    case MemoryType.REFERENCE:
      return "memory.type.reference"
    default:
      return "memory.type.none"
  }
}

export interface MemorySectionProps {
  scope: "system" | "session"
  /** 系统级：哪种智能体。 */
  agentKind?: string
  conversationId?: string
  title: string
  list: Remote<ListMemoriesResponse>
  reload: () => void
  /** 标题后面的状态词（官方订阅会话不加载）。 */
  tag?: string
}

export function MemoryScopeSection({ scope, agentKind, conversationId, title, list, reload, tag }: MemorySectionProps) {
  const _t = useT(NS)
  const nodeId = useCapabilityNodeId(conversationId)
  const rpc = useMemoryRpc(conversationId)
  const [creating, setCreating] = React.useState(false)
  const [editing, setEditing] = React.useState<string | null>(null)
  const target = {
    scope: scope === "system" ? MemoryScope.SYSTEM : MemoryScope.SESSION,
    agentKind: agentKind ?? "",
    conversationId: conversationId ?? "",
  }
  const entries = list.status === "ready" ? list.data.entries : []
  const dir = list.status === "ready" ? list.data.dir : ""

  const save = (file: string, draft: MemoryDraft) =>
    rpc
      .saveMemoryEntry({ meta: commandMeta("memory-save", nodeId), ...target, file, ...draft })
      .then(() => {
        setCreating(false)
        setEditing(null)
        reload()
      })
      .catch((err: unknown) => void toast.error(errorText(err)))

  const remove = (file: string) =>
    rpc
      .deleteMemoryEntry({ meta: commandMeta("memory-delete", nodeId), ...target, file })
      .then(reload)
      .catch((err: unknown) => {
        toast.error(errorText(err))
        reload()
      })

  return (
    <SourceSection
      icon={<BrainIcon />}
      title={title}
      tag={tag}
      count={list.status === "ready" ? entries.length : undefined}
      actions={
        <>
          {dir ? (
            <Hint label={_t("copyPath")} side="top">
              <Button type="button" size="icon-xs" variant="ghost" aria-label={_t("copyPath")} onClick={() => void copyTextToClipboard(dir)}>
                <CopyIcon />
              </Button>
            </Hint>
          ) : null}
          <Hint label={_t("memory.new")} side="top">
            <Button type="button" size="icon-xs" variant="ghost" aria-label={_t("memory.new")} onClick={() => setCreating((v) => !v)}>
              <PlusIcon />
            </Button>
          </Hint>
        </>
      }
    >
      {list.status === "loading" ? (
        <p className="px-4 py-3 text-label text-muted-foreground">{_t("state.loading")}</p>
      ) : list.status === "error" ? (
        <p className="px-4 py-3 text-label text-destructive">{_t("state.loadFailed", { error: list.error })}</p>
      ) : entries.length === 0 && !creating ? (
        <SectionEmpty title={_t("state.noMemories")} />
      ) : (
        <ul>
          {entries.map((entry) =>
            editing === entry.file ? (
              <li key={entry.file} className="border-b border-border/60 last:border-b-0">
                <MemoryForm
                  initial={entry}
                  submitLabel={_t("action.save")}
                  onCancel={() => setEditing(null)}
                  onSubmit={(draft) => save(entry.file, draft)}
                />
              </li>
            ) : (
              <MemoryRow key={entry.file} entry={entry} onOpen={() => setEditing(entry.file)} onDelete={() => void remove(entry.file)} />
            )
          )}
        </ul>
      )}
      {creating ? (
        <div className="border-t border-border">
          <MemoryForm submitLabel={_t("action.create")} onCancel={() => setCreating(false)} onSubmit={(draft) => save("", draft)} />
        </div>
      ) : null}
    </SourceSection>
  )
}

function MemoryRow({ entry, onOpen, onDelete }: { entry: MemoryEntry; onOpen: () => void; onDelete: () => void }) {
  const _t = useT(NS)
  return (
    <li className="flex min-h-10 items-center gap-1 border-b border-border/60 pr-4 text-label transition-colors last:border-b-0 hover:bg-muted/40">
      <button
        type="button"
        onClick={onOpen}
        className="flex min-h-10 min-w-0 flex-1 items-center gap-3 py-1.5 pl-4 text-left outline-none focus-visible:ring-2 focus-visible:ring-ring/40"
      >
        <span className="max-w-56 shrink-0 truncate text-foreground">{entry.name}</span>
        <span className="shrink-0 text-muted-foreground">{_t(memoryTypeKey(entry.type))}</span>
        {entry.description ? (
          <Hint label={entry.description} side="top">
            <span className="min-w-0 flex-1 truncate text-muted-foreground contain-inline-size">{entry.description}</span>
          </Hint>
        ) : (
          <span className="flex-1" />
        )}
      </button>
      <Hint label={_t("action.delete")} side="top">
        <Button type="button" size="icon-xs" variant="ghost" aria-label={_t("action.delete")} onClick={onDelete}>
          <Trash2Icon />
        </Button>
      </Hint>
    </li>
  )
}

interface MemoryDraft {
  name: string
  description: string
  type: MemoryType
  content: string
}

function MemoryForm({
  initial,
  submitLabel,
  onSubmit,
  onCancel,
}: {
  initial?: MemoryEntry
  submitLabel: string
  onSubmit: (draft: MemoryDraft) => Promise<void>
  onCancel: () => void
}) {
  const _t = useT(NS)
  const [name, setName] = React.useState(initial?.name ?? "")
  const [description, setDescription] = React.useState(initial?.description ?? "")
  const [type, setType] = React.useState<MemoryType>(initial?.type || MemoryType.USER)
  const [content, setContent] = React.useState(initial?.content ?? "")
  const [busy, setBusy] = React.useState(false)
  const ready = name.trim() !== "" && description.trim() !== "" && !busy
  return (
    <div className="flex flex-col gap-2 px-4 py-3">
      <div className="flex gap-2">
        <Input
          value={name}
          onChange={(e) => setName(e.target.value)}
          placeholder={_t("memory.name")}
          aria-label={_t("memory.name")}
          className="h-8 w-48 text-label"
        />
        <OptionSelect
          value={String(type)}
          onValueChange={(v) => setType(Number(v) as MemoryType)}
          options={TYPES.map((t) => ({ value: String(t), label: _t(memoryTypeKey(t)) }))}
          aria-label={_t("memory.type")}
          className="w-28"
        />
        <Input
          value={description}
          onChange={(e) => setDescription(e.target.value)}
          placeholder={_t("memory.description")}
          aria-label={_t("memory.description")}
          className="h-8 min-w-0 flex-1 text-label"
        />
      </div>
      <CodeEditor
        value={content}
        onChange={setContent}
        language="markdown"
        minRows={6}
        maxRows={16}
        placeholder={_t("memory.content")}
        aria-label={_t("memory.content")}
      />
      <div className="flex justify-end gap-2">
        <Button type="button" size="sm" variant="ghost" onClick={onCancel}>
          {_t("action.cancel")}
        </Button>
        <Button
          type="button"
          size="sm"
          disabled={!ready}
          onClick={() => {
            setBusy(true)
            void onSubmit({ name: name.trim(), description: description.trim(), type, content }).finally(() => setBusy(false))
          }}
        >
          {submitLabel}
        </Button>
      </div>
    </div>
  )
}

/** Claude Code 按项目工作区的自动记忆（~/.claude/projects/<encoded>/memory/），仅在会话设置页只读展示。 */
export function ProjectAutoMemorySection({ conversationId }: { conversationId: string }) {
  const _t = useT(NS)
  const state = useProjectAutoMemories(conversationId)
  if (state.status !== "ready" || !state.data.applicable || state.data.groups.length === 0) {
    return null
  }
  return (
    <>
      {state.data.groups.map((group) => (
        <ProjectAutoMemoryGroupCard key={group.memoryDir} group={group} title={_t("memory.projectAutoTitle")} />
      ))}
    </>
  )
}

function ProjectAutoMemoryGroupCard({ group, title }: { group: ProjectAutoMemoryGroup; title: string }) {
  const _t = useT(NS)
  const [expandedFile, setExpandedFile] = React.useState<string | null>(null)
  const totalCount = group.entries.length + (group.indexMarkdown.trim() ? 1 : 0)

  return (
    <SourceSection
      icon={<BrainIcon />}
      title={title}
      count={totalCount}
      actions={
        group.memoryDir ? (
          <Hint label={group.memoryDir} side="top">
            <Button
              type="button"
              size="icon-xs"
              variant="ghost"
              aria-label={_t("copyPath")}
              onClick={() => void copyTextToClipboard(group.memoryDir)}
            >
              <CopyIcon />
            </Button>
          </Hint>
        ) : undefined
      }
    >
      <ul>
        {group.indexMarkdown.trim() ? (
          <li className="border-b border-border/60 last:border-b-0">
            <button
              type="button"
              onClick={() => setExpandedFile((cur) => (cur === "MEMORY.md" ? null : "MEMORY.md"))}
              className="flex min-h-10 w-full items-center gap-2.5 px-4 py-1.5 text-left text-label outline-none hover:bg-muted/40 focus-visible:ring-1 focus-visible:ring-ring"
            >
              {expandedFile === "MEMORY.md" ? (
                <ChevronDownIcon className="size-3.5 shrink-0 text-muted-foreground" />
              ) : (
                <ChevronRightIcon className="size-3.5 shrink-0 text-muted-foreground" />
              )}
              <span className="shrink-0 font-mono text-foreground">MEMORY.md</span>
              <SourceBadges source={group.source || "claude-code"} />
              <span className="min-w-0 flex-1 truncate font-mono text-muted-foreground">{group.workspaceRoot}</span>
            </button>
            {expandedFile === "MEMORY.md" ? (
              <pre className="max-h-56 overflow-auto border-t border-border/60 bg-muted/20 px-4 py-2.5 font-mono text-caption whitespace-pre-wrap text-foreground">
                {group.indexMarkdown}
              </pre>
            ) : null}
          </li>
        ) : null}
        {group.entries.map((entry) => {
          const open = expandedFile === entry.file
          return (
            <li key={entry.file} className="border-b border-border/60 last:border-b-0">
              <div className="flex min-h-10 items-center gap-2 pr-4 text-label hover:bg-muted/40">
                <button
                  type="button"
                  onClick={() => setExpandedFile((cur) => (cur === entry.file ? null : entry.file))}
                  className="flex min-h-10 min-w-0 flex-1 items-center gap-2.5 py-1.5 pl-4 text-left outline-none focus-visible:ring-1 focus-visible:ring-ring"
                >
                  {open ? (
                    <ChevronDownIcon className="size-3.5 shrink-0 text-muted-foreground" />
                  ) : (
                    <ChevronRightIcon className="size-3.5 shrink-0 text-muted-foreground" />
                  )}
                  <span className="max-w-52 shrink-0 truncate text-foreground">{entry.name}</span>
                  <SourceBadges source={group.source || "claude-code"} />
                  <span className="min-w-0 flex-1 truncate text-muted-foreground">{entry.description}</span>
                </button>
                {entry.path ? (
                  <Hint label={entry.path} side="top">
                    <Button
                      type="button"
                      size="icon-xs"
                      variant="ghost"
                      aria-label={_t("copyPath")}
                      onClick={() => void copyTextToClipboard(entry.path)}
                    >
                      <CopyIcon />
                    </Button>
                  </Hint>
                ) : null}
              </div>
              {open && entry.content ? (
                <pre className="max-h-56 overflow-auto border-t border-border/60 bg-muted/20 px-4 py-2.5 font-mono text-caption whitespace-pre-wrap text-foreground">
                  {entry.content}
                </pre>
              ) : null}
            </li>
          )
        })}
      </ul>
    </SourceSection>
  )
}
