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

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(`/api${path}`, init);
  if (!res.ok) {
    const body = await res.json().catch(() => ({}));
    throw new Error(body.error ?? `${res.status} ${res.statusText}`);
  }
  return res.status === 204 ? (undefined as T) : res.json();
}

const json = { "Content-Type": "application/json" };

export const api = {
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
  viewUrl: (id: string, version: number) => `/api/pdfs/${id}?v=${version}#navpanes=0&view=FitH`,
  downloadUrl: (id: string) => `/api/pdfs/${id}?download=1`,
};

export const errorText = (e: unknown) => (e instanceof Error ? e.message : String(e));

export const fieldLabel = (f: Field) => f.label || f.name.split(".").pop()!.replace(/\[\d+\]$/, "");

export const formatSize = (n: number) =>
  n < 1024 ? `${n} B` : n < 1048576 ? `${(n / 1024).toFixed(0)} KB` : `${(n / 1048576).toFixed(1)} MB`;
