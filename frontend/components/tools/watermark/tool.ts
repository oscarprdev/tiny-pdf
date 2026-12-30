import { Stamp } from "lucide-react";
import type { Tool } from "@/lib/tools";
import { WatermarkPanel } from "./watermark-panel";

export const tool: Tool | null = { id: "watermark", label: "Watermark", icon: Stamp, Panel: WatermarkPanel, backend: "watermark" };
