import { ArrowLeftRight, Merge, Split, type LucideIcon } from "lucide-react";

export interface Tool {
  id: "convert" | "split" | "merge";
  label: string;
  icon: LucideIcon;
}

/** The actions of the left sidebar. They work on the PDF that is open. */
export const TOOLS: readonly Tool[] = [
  { id: "convert", label: "Convert", icon: ArrowLeftRight },
  { id: "split", label: "Split", icon: Split },
  { id: "merge", label: "Merge", icon: Merge },
];

export type ToolId = Tool["id"];
