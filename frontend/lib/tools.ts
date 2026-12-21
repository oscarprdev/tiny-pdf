import { ArrowLeftRight, FileType, Merge, Split, type LucideIcon } from "lucide-react";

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

export type SplitMode = "pages" | "ranges";

/** The ways to split a PDF. The id is the mode the backend is asked for. */
export const SPLIT_MODES: readonly { id: SplitMode; label: string; hint: string }[] = [
  { id: "pages", label: "Every page", hint: "One PDF for each page." },
  { id: "ranges", label: "Page ranges", hint: "Choose the pages for each PDF." },
];

export interface Format {
  id: "docx";
  label: string;
  extension: string;
  hint: string;
  icon: LucideIcon;
}

/** What a PDF can be converted to. The id is the format the backend is asked for. */
export const FORMATS: readonly Format[] = [
  { id: "docx", label: "Word document", extension: ".docx", hint: "Text and pictures you can edit here or in Word.", icon: FileType },
];
