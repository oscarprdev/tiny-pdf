import { Lock } from "lucide-react";
import type { Tool } from "@/lib/tools";
import { ProtectPanel } from "./protect-panel";

export const tool: Tool | null = { id: "protect", label: "Protect", icon: Lock, Panel: ProtectPanel, backend: "protect" };
