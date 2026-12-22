// Hook 的界面：只登记了一页，还没有内容。

import { WebhookIcon } from "lucide-react"

import { capabilityPlugin } from "../../../ui/capability-plugin"

export const { inject, apply } = capabilityPlugin({ id: "hooks", icon: WebhookIcon, order: 5 })
