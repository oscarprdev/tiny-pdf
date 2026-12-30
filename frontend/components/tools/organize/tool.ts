import { LayoutGrid } from "lucide-react";
import type { Tool } from "@/lib/tools";
import { OrganizePanel } from "./organize-panel";

export const tool: Tool | null = { id: "organize", label: "Organize", icon: LayoutGrid, Panel: OrganizePanel, backend: "organize" };
