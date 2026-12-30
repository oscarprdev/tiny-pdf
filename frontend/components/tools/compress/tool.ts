import { Shrink } from "lucide-react";
import type { Tool } from "@/lib/tools";
import { CompressPanel } from "./compress-panel";

export const tool: Tool | null = { id: "compress", label: "Compress", icon: Shrink, Panel: CompressPanel, backend: "compress" };
