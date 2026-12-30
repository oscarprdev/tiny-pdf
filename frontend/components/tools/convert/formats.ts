import { FileType, type LucideIcon } from "lucide-react";

export interface Format {
  id: string;
  label: string;
  extension: string;
  hint: string;
  icon: LucideIcon;
}

/**
 * What a PDF can be converted to. The id is the format the backend is asked
 * for, and "convert/<id>" is the tool that decides who may use it.
 */
export const FORMATS: readonly Format[] = [
  { id: "docx", label: "Word document", extension: ".docx", hint: "Text and pictures you can edit here or in Word.", icon: FileType },
];
