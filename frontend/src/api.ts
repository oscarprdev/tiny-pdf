import { forget, token, type AuthConfig } from "./auth";
import type { Piece } from "./cut";

export interface PdfFile {
  id: string;
  name: string;
  size: number;
  updated: string;
}

export interface Page {
  width: number;
  height: number;
  svg: string; // text elements carry data-r, the PDF operator they come from
}

/** One PDF of a merged document. */
export interface Part {
  index: number; // position among the PDFs, what the part endpoints take
  name: string;
  start: number; // index of its first page
  pages: number;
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

export interface HistoryVersion {
  id: string;
  kind: "upload" | "edit" | "restore" | "merge" | "move" | "remove" | "split" | "cut";
  time: string;
  size: number;
  current: boolean;
}

export interface Change {
  kind: "field" | "text" | "pages" | "order";
  label: string;
  before: string;
  after: string;
}

/** Fired when the backend turns a request down because the session is gone. */
export const SIGNED_OUT = "tinypdf:signed-out";

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  let res: Response;
  const headers = new Headers(init.headers);
  const t = token();
  if (t) headers.set("Authorization", `Bearer ${t}`);
  try {
    res = await fetch(`/api${path}`, { ...init, headers });
  } catch {
    throw new Error("Can't reach the server. Check your connection and try again.");
  }
  if (res.status === 401 && t) {
    forget();
    window.dispatchEvent(new Event(SIGNED_OUT));
  }
  if (!res.ok) {
    const body = await res.json().catch(() => ({}));
    throw new Error(body.error ?? `${res.status} ${res.statusText}`);
  }
  return res.status === 204 ? (undefined as T) : res.json();
}

const json = { "Content-Type": "application/json" };

/** API version this UI needs; must match Version in backend/internal/api. */
export const BACKEND_VERSION = 11;

/** Adds the session token to a URL the browser loads itself (PDF, download, image), where no header can be set. */
export function withToken(url: string): string {
  const t = token();
  if (!t) return url;
  const [path, hash = ""] = url.split("#");
  return `${path}${path.includes("?") ? "&" : "?"}token=${encodeURIComponent(t)}${hash && `#${hash}`}`;
}

/** The page images are loaded by the browser too, so their URLs carry the token. */
function signImages(pages: Page[]): Page[] {
  return pages.map((p) => ({ ...p, svg: p.svg.replace(/(href="[^"]*\/images\/\d+)"/g, (_, url) => `${withToken(url)}"`) }));
}

export const OUTDATED =
  "The backend running on :8080 is an older version. Stop it (Ctrl+C or make stop) and run make run again.";

export const api = {
  health: async () => {
    const res = await fetch("/api/health");
    const body = res.ok ? await res.json() : {};
    // auth is null when the backend needs no sign-in.
    return { version: Number(body.version) || 1, auth: (body.auth ?? null) as AuthConfig | null, demo: body.demo === true };
  },
  list: () => request<PdfFile[]>("/pdfs"),
  upload: (file: File) =>
    request<PdfFile>(`/pdfs?name=${encodeURIComponent(file.name)}`, {
      method: "POST",
      body: file,
      headers: { "Content-Type": "application/pdf" },
    }),
  remove: (id: string) => request<void>(`/pdfs/${id}`, { method: "DELETE" }),
  /** Appends the pages of another stored PDF to the end of `id`. */
  merge: (id: string, source: string) =>
    request<PdfFile>(`/pdfs/${id}/merge?source=${encodeURIComponent(source)}`, { method: "POST" }),
  /** Appends the pages of a PDF from the computer, without storing it. */
  mergeFile: (id: string, file: File) =>
    request<PdfFile>(`/pdfs/${id}/merge?name=${encodeURIComponent(file.name)}`, {
      method: "POST",
      body: file,
      headers: { "Content-Type": "application/pdf" },
    }),
  /** Moves a PDF of a merged document to another position. */
  movePart: (id: string, from: number, to: number) =>
    request<PdfFile>(`/pdfs/${id}/parts/${from}/move?to=${to}`, { method: "POST" }),
  /** Makes every page of a PDF a PDF of its own. */
  splitPart: (id: string, index: number) => request<PdfFile>(`/pdfs/${id}/parts/${index}/split`, { method: "POST" }),
  /** Takes a PDF out of a merged document. */
  removePart: (id: string, index: number) => request<PdfFile>(`/pdfs/${id}/parts/${index}`, { method: "DELETE" }),
  pages: async (id: string) => {
    const res = await request<{ pages: Page[]; edits: TextEdit[]; parts: Part[] }>(`/pdfs/${id}/pages`);
    return { ...res, pages: signImages(res.pages) };
  },
  createEdit: (id: string, sel: TextSelection) =>
    request<TextEdit>(`/pdfs/${id}/text`, { method: "POST", body: JSON.stringify({ ...sel, text: "" }), headers: json }),
  updateEdit: (id: string, page: number, edit: number, text: string) =>
    request<TextEdit>(`/pdfs/${id}/text`, { method: "POST", body: JSON.stringify({ page, edit, text }), headers: json }),
  /** Moves a piece of a page to another place on it; numbers are fractions of the page. */
  cut: (id: string, piece: Piece) =>
    request<PdfFile>(`/pdfs/${id}/cut`, { method: "POST", body: JSON.stringify(piece), headers: json }),
  /** Sets form fields, given as field name to value. Checkboxes take their on state or "Off". */
  fill: (id: string, values: Record<string, string>) =>
    request<unknown>(`/pdfs/${id}/fields`, { method: "PUT", body: JSON.stringify(values), headers: json }),
  viewUrl: (id: string, version: number) => withToken(`/api/pdfs/${id}?v=${version}#navpanes=0&view=FitH`),
  downloadUrl: (id: string) => withToken(`/api/pdfs/${id}?download=1`),
  history: (id: string) => request<HistoryVersion[]>(`/pdfs/${id}/history`),
  versionPages: async (id: string, ver: string) => {
    const res = await request<{ pages: Page[]; parts: Part[] }>(`/pdfs/${id}/history/${ver}/pages`);
    return { ...res, pages: signImages(res.pages) };
  },
  changes: (id: string, ver: string) => request<Change[]>(`/pdfs/${id}/history/${ver}/changes`),
  restore: (id: string, ver: string) => request<PdfFile>(`/pdfs/${id}/history/${ver}/restore`, { method: "POST" }),
  versionUrl: (id: string, ver: string, download = false) =>
    withToken(`/api/pdfs/${id}/history/${ver}${download ? "?download=1" : "#navpanes=0&view=FitH"}`),
};

export const editKey = (e: { page: number; id: number }) => `${e.page}:${e.id}`;

export const errorText = (e: unknown) => (e instanceof Error ? e.message : String(e));

export const kindLabel: Record<HistoryVersion["kind"], string> = {
  upload: "Uploaded",
  edit: "Edited",
  restore: "Restored",
  merge: "Merged",
  move: "Moved",
  remove: "Removed",
  split: "Split",
  cut: "Moved a piece",
};

/** 19 Dec 2026 */
export const formatDate = (iso: string) =>
  new Date(iso).toLocaleDateString("en-GB", { day: "numeric", month: "short", year: "numeric" });

/** 19 Dec 2026, 12:20 */
export const formatDateTime = (iso: string) =>
  `${formatDate(iso)}, ${new Date(iso).toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit" })}`;

/** "just now", "5 min ago", "3 h ago", then the date and time. */
export function timeAgo(iso: string): string {
  const s = (Date.now() - new Date(iso).getTime()) / 1000;
  if (s < 45) return "just now";
  if (s < 3600) return `${Math.round(s / 60)} min ago`;
  if (s < 86400) return `${Math.round(s / 3600)} h ago`;
  return formatDateTime(iso);
}

export const formatSize = (n: number) =>
  n < 1024 ? `${n} B` : n < 1048576 ? `${(n / 1024).toFixed(0)} KB` : `${(n / 1048576).toFixed(1)} MB`;
