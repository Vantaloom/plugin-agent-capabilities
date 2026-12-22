// Vantaloom 统一管理的技能（系统级 / 本会话）：
//   · 系统级含 Vantaloom 自管技能与已开启同步的各外部智能体用户级技能（标来源；外部原地引用的技能只读不可删，但可启停）；
//   · 会话级仅管本会话专属技能。改动在下一条用户消息时生效。

import * as React from "react"
import { type ListSkillsResponse, type Skill, SkillScope } from "@vantaloom/contracts"
import { CopyIcon, FolderInputIcon, PlusIcon, Trash2Icon, ZapIcon } from "lucide-react"

import { Button } from "@vantaloom/ui/components/button"
import { CodeEditor } from "@vantaloom/ui/components/code-editor"
import { Input } from "@vantaloom/ui/components/input"
import { toast } from "@vantaloom/ui/components/sonner"
import { Switch } from "@vantaloom/ui/components/switch"
import { copyTextToClipboard } from "@vantaloom/ui/lib/clipboard"
import { useFilePicker } from "@vantaloom/plugin-sdk/shared/file-picker"
import { Hint } from "@vantaloom/plugin-sdk/shared/hint"
import { useT } from "@vantaloom/plugin-sdk/shared/i18n"

import { commandMeta, errorText, type ScopeSectionProps, useCapabilityNodeId } from "../../../ui/capability-rpc"
import { SectionEmpty, SourceBadges, SourceSection } from "../../../ui/context-source-list"
import { NS } from "../../../ui/i18n"
import { useSkillsRpc } from "./skills-rpc"

function scopeEnum(scope: "system" | "session"): SkillScope {
  return scope === "system" ? SkillScope.SYSTEM : SkillScope.SESSION
}

export function SkillScopeSection({ scope, conversationId, list, reload, tag }: ScopeSectionProps<ListSkillsResponse>) {
  const _t = useT(NS)
  const nodeId = useCapabilityNodeId(conversationId)
  const rpc = useSkillsRpc(conversationId)
  const picker = useFilePicker()
  const [creating, setCreating] = React.useState(false)
  const target = { scope: scopeEnum(scope), conversationId: conversationId ?? "" }
  const skills = list.status === "ready" ? (scope === "system" ? list.data.system : list.data.session) : []

  const run = (p: Promise<unknown>) =>
    p.then(reload).catch((err: unknown) => {
      toast.error(errorText(err))
      reload()
    })

  const importFolder = async () => {
    if (!picker) return
    const picked = await picker.open({
      mode: "folder",
      title: _t("skills.import"),
      okLabel: _t("skills.importOk"),
      ...(nodeId !== "local" ? { machine: nodeId } : {}),
    })
    const dir = picked?.paths[0]
    if (!dir) return
    await run(rpc.importSkill({ meta: commandMeta("skill-import", nodeId), ...target, sourceDir: dir }))
  }

  return (
    <SourceSection
      icon={<ZapIcon />}
      title={_t(scope === "system" ? "level.system" : "level.session")}
      tag={tag}
      count={list.status === "ready" ? skills.length : undefined}
      actions={
        <>
          {picker ? (
            <Hint label={_t("skills.import")} side="top">
              <Button type="button" size="icon-xs" variant="ghost" aria-label={_t("skills.import")} onClick={() => void importFolder()}>
                <FolderInputIcon />
              </Button>
            </Hint>
          ) : null}
          <Hint label={_t("skills.new")} side="top">
            <Button type="button" size="icon-xs" variant="ghost" aria-label={_t("skills.new")} onClick={() => setCreating((v) => !v)}>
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
      ) : skills.length === 0 && !creating ? (
        <SectionEmpty title={_t("state.noSkills")} />
      ) : (
        <ul>
          {skills.map((sk) => (
            <SkillRow
              key={sk.name}
              skill={sk}
              showSource={scope === "system"}
              onToggle={(enabled) => void run(rpc.setSkillEnabled({ meta: commandMeta("skill-enable", nodeId), ...target, name: sk.name, enabled }))}
              onDelete={() => void run(rpc.deleteSkill({ meta: commandMeta("skill-delete", nodeId), ...target, name: sk.name }))}
            />
          ))}
        </ul>
      )}
      {creating ? (
        <NewSkillForm
          onCancel={() => setCreating(false)}
          onCreate={(name, description, body) =>
            rpc
              .createSkill({ meta: commandMeta("skill-create", nodeId), ...target, name, description, body })
              .then(() => {
                setCreating(false)
                reload()
              })
              .catch((err: unknown) => void toast.error(errorText(err)))
          }
        />
      ) : null}
    </SourceSection>
  )
}

function SkillRow({
  skill,
  showSource,
  onToggle,
  onDelete,
}: {
  skill: Skill
  showSource: boolean
  onToggle: (enabled: boolean) => void
  onDelete: () => void
}) {
  const _t = useT(NS)
  const secondary = skill.error || skill.description
  return (
    <li className="flex min-h-10 items-center gap-3 border-b border-border/60 px-4 py-1.5 text-label last:border-b-0">
      <Hint label={skill.skillMdPath} side="top">
        <span className="max-w-56 shrink-0 truncate font-mono text-foreground">{skill.name}</span>
      </Hint>
      {showSource ? <SourceBadges source={skill.source} sources={skill.sources} /> : null}
      {secondary ? (
        <Hint label={secondary} side="top">
          <span className={`min-w-0 flex-1 truncate contain-inline-size ${skill.error ? "text-destructive" : "text-muted-foreground"}`}>
            {secondary}
          </span>
        </Hint>
      ) : (
        <span className="flex-1" />
      )}
      {skill.shadowed ? <span className="shrink-0 text-muted-foreground">{_t("tag.shadowed")}</span> : null}
      <Switch checked={skill.enabled} onCheckedChange={onToggle} aria-label={_t("toggle.enabled")} />
      {skill.readOnly ? (
        <Hint label={_t("copyPath")} side="top">
          <Button
            type="button"
            size="icon-xs"
            variant="ghost"
            aria-label={_t("copyPath")}
            onClick={() => void copyTextToClipboard(skill.skillMdPath)}
          >
            <CopyIcon />
          </Button>
        </Hint>
      ) : (
        <Hint label={_t("action.delete")} side="top">
          <Button type="button" size="icon-xs" variant="ghost" aria-label={_t("action.delete")} onClick={onDelete}>
            <Trash2Icon />
          </Button>
        </Hint>
      )}
    </li>
  )
}

function NewSkillForm({
  onCreate,
  onCancel,
}: {
  onCreate: (name: string, description: string, body: string) => Promise<void>
  onCancel: () => void
}) {
  const _t = useT(NS)
  const [name, setName] = React.useState("")
  const [description, setDescription] = React.useState("")
  const [body, setBody] = React.useState("")
  const [busy, setBusy] = React.useState(false)
  const ready = name.trim() !== "" && description.trim() !== "" && !busy
  return (
    <div className="flex flex-col gap-2 border-t border-border px-4 py-3">
      <div className="flex gap-2">
        <Input
          value={name}
          onChange={(e) => setName(e.target.value)}
          placeholder={_t("skills.name")}
          aria-label={_t("skills.name")}
          className="h-8 w-48 font-mono text-label"
        />
        <Input
          value={description}
          onChange={(e) => setDescription(e.target.value)}
          placeholder={_t("skills.description")}
          aria-label={_t("skills.description")}
          className="h-8 min-w-0 flex-1 text-label"
        />
      </div>
      <CodeEditor
        value={body}
        onChange={setBody}
        language="markdown"
        minRows={6}
        maxRows={16}
        placeholder={_t("skills.body")}
        aria-label={_t("skills.body")}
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
            void onCreate(name.trim(), description.trim(), body).finally(() => setBusy(false))
          }}
        >
          {_t("action.create")}
        </Button>
      </div>
    </div>
  )
}
