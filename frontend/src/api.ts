export interface PdfFile {
  id: string;
  name: string;
  size: number;
  updated: string;
}

export interface Field {
  name: string;
  label?: string;
  type: "text" | "checkbox" | "radio" | "choice";
  value: string;
  options?: string[];
  multiline?: boolean;
  readOnly?: boolean;
  maxLen?: number;
}

export interface Page {
  width: number;
  height: number;
  svg: string; // text elements carry data-r, the PDF operator they come from
}

export interface TextEdit {
  page: number;
  id: number;
  original: string;
  text: string;
}

export interface TextPos {
  run: number;
  offset: number; // UTF-16 offset, as the Selection API reports it
}

export interface TextSelection {
  page: number;
  start: TextPos;
  end: TextPos;
  selected: string;
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(`/api${path}`, init);
  if (!res.ok) {
    const body = await res.json().catch(() => ({}));
    throw new Error(body.error ?? `${res.status} ${res.statusText}`);
  }
  return res.status === 204 ? (undefined as T) : res.json();
}

const json = { "Content-Type": "application/json" };

/** API version this UI needs; must match Version in backend/internal/api. */
export const BACKEND_VERSION = 2;

export const OUTDATED =
  "The backend running on :8080 is an older version. Stop it (Ctrl+C or make stop) and run make run again.";

export const api = {
  health: async () => {
    const res = await fetch("/api/health");
    const body = res.ok ? await res.json() : {};
    return { version: Number(body.version) || 1 };
  },
  list: () => request<PdfFile[]>("/pdfs"),
  upload: (file: File) =>
    request<PdfFile>(`/pdfs?name=${encodeURIComponent(file.name)}`, {
      method: "POST",
      body: file,
      headers: { "Content-Type": "application/pdf" },
    }),
  fields: (id: string) => request<Field[]>(`/pdfs/${id}/fields`),
  fill: (id: string, values: Record<string, string>) =>
    request<Field[]>(`/pdfs/${id}/fields`, { method: "PUT", body: JSON.stringify(values), headers: json }),
  remove: (id: string) => request<void>(`/pdfs/${id}`, { method: "DELETE" }),
  pages: (id: string) => request<{ pages: Page[]; edits: TextEdit[] }>(`/pdfs/${id}/pages`),
  createEdit: (id: string, sel: TextSelection) =>
    request<TextEdit>(`/pdfs/${id}/text`, { method: "POST", body: JSON.stringify({ ...sel, text: "" }), headers: json }),
  updateEdit: (id: string, page: number, edit: number, text: string) =>
    request<TextEdit>(`/pdfs/${id}/text`, { method: "POST", body: JSON.stringify({ page, edit, text }), headers: json }),
  viewUrl: (id: string, version: number) => `/api/pdfs/${id}?v=${version}#navpanes=0&view=FitH`,
  downloadUrl: (id: string) => `/api/pdfs/${id}?download=1`,
};

export const editKey = (e: { page: number; id: number }) => `${e.page}:${e.id}`;

export const errorText = (e: unknown) => (e instanceof Error ? e.message : String(e));

export const fieldLabel = (f: Field) => f.label || f.name.split(".").pop()!.replace(/\[\d+\]$/, "");

export const formatSize = (n: number) =>
  n < 1024 ? `${n} B` : n < 1048576 ? `${(n / 1024).toFixed(0)} KB` : `${(n / 1048576).toFixed(1)} MB`;
