import type { FileKind } from "@/lib/files";

export interface Format {
  id: FileKind;
  label: string;
  hint: string;
}

/**
 * What a PDF can be converted to. The id is the format the backend is asked
 * for, and "convert/<id>" is the tool that decides who may use it.
 */
export const FORMATS: readonly Format[] = [
  { id: "docx", label: "Word document", hint: "Text and pictures you can edit here or in Word." },
  { id: "xlsx", label: "Excel workbook", hint: "Text in cells, a sheet for each page. Tables are guessed." },
  { id: "pptx", label: "PowerPoint slides", hint: "A slide for each page, with text you can edit." },
  { id: "html", label: "HTML page", hint: "Text and pictures, without the page layout." },
  { id: "jpg", label: "JPG pictures", hint: "Each page as a picture. Several come in a .zip." },
  { id: "png", label: "PNG pictures", hint: "Like JPG, sharper and larger." },
];
