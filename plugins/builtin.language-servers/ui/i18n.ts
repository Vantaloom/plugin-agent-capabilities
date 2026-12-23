"use client"

export const NS = "language-servers"

export const MESSAGES = {
  zh: {
    "plugin.name": "语言服务",
    "plugin.summary": "把语言服务器接进智能体",
    "page.description": "把已装好的语言服务器接进智能体：诊断、跳转、引用、符号。",
  },
  en: {
    "plugin.name": "Language servers",
    "plugin.summary": "Connects language servers to agents",
    "page.description": "Gives agents diagnostics, go to definition, references and symbols from the language servers you have installed.",
  },
} as const
