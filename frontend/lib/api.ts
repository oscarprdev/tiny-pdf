import { forget, token, type AuthConfig } from "./auth";
import { fileKind } from "./files";

export interface StoredFile {
  id: string;
  name: string;
  size: number;
  updated: string;
}

export interface DocRun {
  text: string;
  bold?: boolean;
  italic?: boolean;
  underline?: boolean;
}

/** A paragraph, a heading or a picture of a converted document. */
export interface DocBlock {
  kind: "p" | "h1" | "h2" | "h3" | "img";
  runs?: DocRun[];
  image?: string; // the name of the picture, for kind "img"
  width?: number; // its size in points
  height?: number;
}

export interface WordDoc {
  source: string; // the PDF it was made from
  blocks: DocBlock[] | null;
}

export interface Page {
  width: number;
  height: number;
  svg: string; // the page drawn as SVG by the backend
}

/** What the signed-in user may do beyond their own files, as the backend says. */
export interface Access {
  admin: boolean;
  save: boolean; // Save can put a copy of a file in the bucket
}

export const NO_ACCESS: Access = { admin: false, save: false };

/** Fired when the backend turns a request down because the session is gone. */
export const SIGNED_OUT = "tinypdf:signed-out";

/** API version this UI needs; must match Version in backend/internal/api. */
export const BACKEND_VERSION = 17;

export const errorText = (e: unknown) => (e instanceof Error ? e.message : String(e));

/** A request the backend turned down, with its HTTP status. */
export class ApiError extends Error {
  status: number;
  constructor(message: string, status: number) {
    super(message);
    this.name = "ApiError";
    this.status = status;
  }
}

/** True when the backend has no such file: it was deleted, or the address is wrong. */
export const isNotFound = (e: unknown) => e instanceof ApiError && e.status === 404;

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers);
  const t = token();
  if (t) headers.set("Authorization", `Bearer ${t}`);
  let res: Response;
  try {
    res = await fetch(`/api${path}`, { ...init, headers });
  } catch {
    throw new Error("Can’t reach the server. Check your connection and try again.");
  }
  if (res.status === 401 && t) {
    forget();
    window.dispatchEvent(new Event(SIGNED_OUT));
  }
  if (!res.ok) {
    const body = await res.json().catch(() => ({}));
    throw new ApiError(body.error ?? `${res.status} ${res.statusText}`, res.status);
  }
  return res.status === 204 ? (undefined as T) : res.json();
}

/** Adds the session token to a URL the browser loads itself (download, image), where no header can be set. */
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

export const api = {
  health: async () => {
    let res: Response;
    try {
      res = await fetch("/api/health");
    } catch {
      throw new Error("Can’t reach the server. Check your connection and try again.");
    }
    const body = res.ok ? await res.json() : {};
    // auth is null when the backend needs no sign-in.
    return {
      version: Number(body.version) || 1,
      auth: (body.auth ?? null) as AuthConfig | null,
      demo: body.demo === true,
    };
  },
  me: () => request<Access>("/me"),
  /** The PDFs and the documents made from them. */
  list: async () => {
    const [pdfs, docs] = await Promise.all([request<StoredFile[]>("/pdfs"), request<StoredFile[]>("/docs")]);
    return [...pdfs, ...docs];
  },
  upload: (file: File) =>
    request<StoredFile>(`/pdfs?name=${encodeURIComponent(file.name)}`, {
      method: "POST",
      body: file,
      headers: { "Content-Type": "application/pdf" },
    }),
  pages: async (id: string) => {
    const res = await request<{ pages: Page[] }>(`/pdfs/${id}/pages`);
    return signImages(res.pages);
  },
  downloadUrl: (id: string) => withToken(`/api/pdfs/${id}?download=1`),
  /** Makes a new file of another format from a PDF. The PDF stays as it is. */
  convert: (id: string, to: string) => request<StoredFile>(`/pdfs/${id}/convert?to=${encodeURIComponent(to)}`, { method: "POST" }),
  /** Makes new PDFs from some pages of a PDF: one for each page, or one for each range like "1-3, 5". The PDF stays as it is. */
  split: (id: string, how: { mode: "pages" } | { mode: "ranges"; ranges: string }) =>
    request<StoredFile[]>(`/pdfs/${id}/split`, { method: "POST", body: JSON.stringify(how), headers: { "Content-Type": "application/json" } }),
  /** Makes a new PDF from a PDF followed by others, in the order given. None of them changes. */
  combine: (id: string, sources: string[]) =>
    request<StoredFile>(`/pdfs/${id}/combine`, { method: "POST", body: JSON.stringify({ sources }), headers: { "Content-Type": "application/json" } }),
  doc: (id: string) => request<WordDoc>(`/docs/${id}`),
  saveDoc: (id: string, doc: WordDoc) =>
    request<StoredFile>(`/docs/${id}`, { method: "PUT", body: JSON.stringify(doc), headers: { "Content-Type": "application/json" } }),
  docDownloadUrl: (id: string) => withToken(`/api/docs/${id}/download`),
  docImageUrl: (id: string, name: string) => withToken(`/api/docs/${id}/images/${name}`),
  /** Gives a PDF or a document a new name. Its id changes with it. */
  rename: (id: string, name: string) =>
    request<StoredFile>(fileUrl(id), { method: "PATCH", body: JSON.stringify({ name }), headers: { "Content-Type": "application/json" } }),
  remove: (id: string) => request<void>(fileUrl(id), { method: "DELETE" }),
  /** Puts a copy at the root of the bucket under the file's name. A taken name fails with 409 unless replace is set. */
  saveToBucket: (id: string, replace: boolean) => request<{ name: string }>(`${fileUrl(id)}/save${replace ? "?replace=1" : ""}`, { method: "POST" }),
};

/** Where a file lives in the API: PDFs under /pdfs, documents under /docs. */
function fileUrl(id: string) {
  return `${fileKind(id) === "docx" ? "/docs" : "/pdfs"}/${id}`;
}
