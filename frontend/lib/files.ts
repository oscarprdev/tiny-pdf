import { FileArchive, FileCode, FileImage, FileSpreadsheet, FileText, FileType, Presentation, type LucideIcon } from "lucide-react";

export type FileKind = "pdf" | "docx" | "xlsx" | "pptx" | "html" | "png" | "jpg" | "zip";

interface Kind {
  label: string;
  icon: LucideIcon;
  opens: boolean; // it has a view, and so an address and a tab; the others are only downloaded
}

/** Every kind of file, by the extension its ids end in. */
export const KINDS: Record<FileKind, Kind> = {
  pdf: { label: "PDF", icon: FileText, opens: true },
  docx: { label: "Word", icon: FileType, opens: true },
  xlsx: { label: "Excel", icon: FileSpreadsheet, opens: false },
  pptx: { label: "PowerPoint", icon: Presentation, opens: false },
  html: { label: "HTML", icon: FileCode, opens: false },
  png: { label: "PNG", icon: FileImage, opens: false },
  jpg: { label: "JPG", icon: FileImage, opens: false },
  zip: { label: "ZIP", icon: FileArchive, opens: false },
};

export function fileKind(id: string): FileKind {
  const ext = id.slice(id.lastIndexOf(".") + 1);
  return Object.hasOwn(KINDS, ext) ? (ext as FileKind) : "pdf";
}

/** True for a file with a view: only those have an address and a tab. */
export const canOpen = (id: string) => KINDS[fileKind(id)].opens;

/** The address of the app's overview; "/" is the landing page. */
export const APP_HOME = "/app";

/** The address of a PDF's detail view. */
export const pdfHref = (id: string) => `/pdf?id=${encodeURIComponent(id)}`;

/** The address of a document's editor. */
export const docHref = (id: string) => `/doc?id=${encodeURIComponent(id)}`;

/** Where a file that canOpen() opens: PDFs in the PDF view, documents in the editor. */
export const fileHref = (id: string) => (fileKind(id) === "docx" ? docHref(id) : pdfHref(id));
