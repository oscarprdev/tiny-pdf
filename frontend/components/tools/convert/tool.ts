import { ArrowLeftRight } from "lucide-react";
import type { Tool } from "@/lib/tools";
import { ConvertPanel } from "./convert-panel";

export const tool: Tool | null = { id: "convert", label: "Convert", icon: ArrowLeftRight, Panel: ConvertPanel };
