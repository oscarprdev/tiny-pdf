import { FileText, FileType, type LucideIcon } from "lucide-react";

export type FileKind = "pdf" | "docx";

/** The ids of converted documents end in the extension of their format. */
export const fileKind = (id: string): FileKind => (id.endsWith(".docx") ? "docx" : "pdf");

export const KINDS: Record<FileKind, { label: string; icon: LucideIcon }> = {
  pdf: { label: "PDF", icon: FileText },
  docx: { label: "Word", icon: FileType },
};

/** The address of a PDF's detail view. */
export const pdfHref = (id: string) => `/pdf?id=${encodeURIComponent(id)}`;

/** The address of a document's editor. */
export const docHref = (id: string) => `/doc?id=${encodeURIComponent(id)}`;

/** Where a file opens: PDFs in the PDF view, documents in the editor. */
export const fileHref = (id: string) => (fileKind(id) === "docx" ? docHref(id) : pdfHref(id));
