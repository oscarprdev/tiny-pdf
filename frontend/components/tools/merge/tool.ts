import { Merge } from "lucide-react";
import type { Tool } from "@/lib/tools";
import { MergePanel } from "./merge-panel";

export const tool: Tool | null = { id: "merge", label: "Merge", icon: Merge, Panel: MergePanel };
