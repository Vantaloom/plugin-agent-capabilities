// 「添加 MCP 服务」表单里一行一个的键值（环境变量 KEY=VALUE、请求头 Name: value）。空行跳过；没有分隔符、键是空的行报错。

export type KeyValueParse = { ok: true; pairs: Record<string, string> } | { ok: false; line: string }

export function parseKeyValueLines(text: string, separator: "=" | ":"): KeyValueParse {
  const pairs: Record<string, string> = {}
  for (const raw of text.split(/\r?\n/)) {
    const line = raw.trim()
    if (!line) continue
    const at = line.indexOf(separator)
    if (at <= 0) return { ok: false, line }
    const key = line.slice(0, at).trim()
    if (!key) return { ok: false, line }
    pairs[key] = line.slice(at + 1).trim()
  }
  return { ok: true, pairs }
}
