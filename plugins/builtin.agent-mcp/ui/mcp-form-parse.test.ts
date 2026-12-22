import assert from "node:assert/strict"
import test from "node:test"

import { parseKeyValueLines } from "./mcp-form-parse.ts"

test("env lines: KEY=VALUE, values may contain =", () => {
  const got = parseKeyValueLines("GITHUB_TOKEN=ghp_x\n\n  A = b=c \r\n", "=")
  assert.deepEqual(got, { ok: true, pairs: { GITHUB_TOKEN: "ghp_x", A: "b=c" } })
})

test("header lines: Name: value", () => {
  const got = parseKeyValueLines("Authorization: Bearer k:1", ":")
  assert.deepEqual(got, { ok: true, pairs: { Authorization: "Bearer k:1" } })
})

test("a line without a key is reported", () => {
  assert.deepEqual(parseKeyValueLines("=x", "="), { ok: false, line: "=x" })
  assert.deepEqual(parseKeyValueLines("novalue", "="), { ok: false, line: "novalue" })
})
