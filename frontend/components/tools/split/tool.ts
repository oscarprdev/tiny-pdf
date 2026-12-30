import { Split } from "lucide-react";
import type { Tool } from "@/lib/tools";
import { SplitPanel } from "./split-panel";

export const tool: Tool | null = { id: "split", label: "Split", icon: Split, Panel: SplitPanel };
