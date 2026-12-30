import { ScanText } from "lucide-react";
import type { Tool } from "@/lib/tools";
import { OcrPanel } from "./ocr-panel";

export const tool: Tool | null = { id: "ocr", label: "OCR", icon: ScanText, Panel: OcrPanel, backend: "ocr" };
