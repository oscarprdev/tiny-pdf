import { forget, token, type AuthConfig } from "./auth";
import { fileKind } from "./files";
import { leave } from "./leave";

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

/** API version this UI needs; must match Version in backend/internal/api. */
export const BACKEND_VERSION = 18;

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

export const UNREACHABLE = "Can’t reach the server. Check your connection and try again.";

/** The error of a request the backend turned down, with the reason it gave. */
export async function apiError(res: Response) {
  const body = await res.json().catch(() => ({}));
  return new ApiError(body.error ?? `${res.status} ${res.statusText}`, res.status);
}

/**
 * The token this page was opened with, and the only one it ever sends: work
 * still running after a sign-out can't go on in the account that comes next.
 */
export const pageToken = typeof window === "undefined" ? "" : token();

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers);
  if (pageToken) headers.set("Authorization", `Bearer ${pageToken}`);
  let res: Response;
  try {
    res = await fetch(`/api${path}`, { ...init, headers });
  } catch {
    throw new Error(UNREACHABLE);
  }
  if (res.status === 401 && pageToken) {
    if (token() === pageToken) forget(); // never another tab's newer one
    leave();
  }
  if (!res.ok) throw await apiError(res);
  return res.status === 204 ? (undefined as T) : res.json();
}

/** Adds the session token to a URL the browser loads itself (download, image), where no header can be set. */
export function withToken(url: string): string {
  if (!pageToken) return url;
  const [path, hash = ""] = url.split("#");
  return `${path}${path.includes("?") ? "&" : "?"}token=${encodeURIComponent(pageToken)}${hash && `#${hash}`}`;
}

/** The page images are loaded by the browser too, so their URLs carry the token. */
function signImages(pages: Page[]): Page[] {
  return pages.map((p) => ({ ...p, svg: p.svg.replace(/(href="[^"]*\/images\/\d+)"/g, (_, url) => `${withToken(url)}"`) }));
}

export type SplitHow = { mode: "pages" } | { mode: "ranges"; ranges: string };

/**
 * What the UI does with files, wherever they are kept: on the server for
 * someone signed in (serverStore, below), in the browser for a guest (guest.ts).
 */
export interface FileStore {
  /** The PDFs and the documents made from them. */
  list(): Promise<StoredFile[]>;
  upload(file: File): Promise<StoredFile>;
  pages(id: string): Promise<Page[]>;
  /** Saves a PDF, or a document as its .docx file, to the computer. */
  download(id: string): Promise<void>;
  /** Makes a new file of another format from a PDF. The PDF stays as it is. */
  convert(id: string, to: string): Promise<StoredFile>;
  /** Makes new PDFs from some pages of a PDF: one for each page, or one for each range like "1-3, 5". The PDF stays as it is. */
  split(id: string, how: SplitHow): Promise<StoredFile[]>;
  /** Makes a new PDF from a PDF followed by others, in the order given. None of them changes. */
  combine(id: string, sources: string[]): Promise<StoredFile>;
  doc(id: string): Promise<WordDoc>;
  saveDoc(id: string, doc: WordDoc): Promise<void>;
  /** The address of a document's picture, once doc() has loaded the document. */
  docImageUrl(id: string, name: string): string;
  /** Gives a PDF or a document a new name. Its id changes with it. */
  rename(id: string, name: string): Promise<StoredFile>;
  remove(id: string): Promise<void>;
}

/** Has the browser save what is at url. An empty name leaves it to the server. */
export function saveAs(url: string, name = "") {
  const link = document.createElement("a");
  link.href = url;
  link.download = name;
  document.body.append(link);
  link.click();
  link.remove();
}

/** Where a file lives in the API: PDFs under /pdfs, documents under /docs. */
export function fileUrl(id: string) {
  return `${fileKind(id) === "docx" ? "/docs" : "/pdfs"}/${id}`;
}

const sendJson = (method: string, body: unknown): RequestInit => ({
  method,
  body: JSON.stringify(body),
  headers: { "Content-Type": "application/json" },
});

/** The files of someone signed in, or of everyone when the backend needs no sign-in. */
export const serverStore: FileStore = {
  list: async () => {
    const [pdfs, docs] = await Promise.all([request<StoredFile[]>("/pdfs"), request<StoredFile[]>("/docs")]);
    return [...pdfs, ...docs];
  },
  upload: (file) =>
    request<StoredFile>(`/pdfs?name=${encodeURIComponent(file.name)}`, {
      method: "POST",
      body: file,
      headers: { "Content-Type": "application/pdf" },
    }),
  pages: async (id) => {
    const res = await request<{ pages: Page[] }>(`/pdfs/${id}/pages`);
    return signImages(res.pages);
  },
  download: async (id) => saveAs(withToken(`/api${fileUrl(id)}${fileKind(id) === "docx" ? "/download" : "?download=1"}`)),
  convert: (id, to) => request<StoredFile>(`/pdfs/${id}/convert?to=${encodeURIComponent(to)}`, { method: "POST" }),
  split: (id, how) => request<StoredFile[]>(`/pdfs/${id}/split`, sendJson("POST", how)),
  combine: (id, sources) => request<StoredFile>(`/pdfs/${id}/combine`, sendJson("POST", { sources })),
  doc: (id) => request<WordDoc>(`/docs/${id}`),
  saveDoc: async (id, doc) => {
    await request<StoredFile>(`/docs/${id}`, sendJson("PUT", doc));
  },
  docImageUrl: (id, name) => withToken(`/api/docs/${id}/images/${name}`),
  rename: (id, name) => request<StoredFile>(fileUrl(id), sendJson("PATCH", { name })),
  remove: (id) => request<void>(fileUrl(id), { method: "DELETE" }),
};

/** What only the backend answers, whoever is asking. */
export const api = {
  health: async () => {
    let res: Response;
    try {
      res = await fetch("/api/health");
    } catch {
      throw new Error(UNREACHABLE);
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
  /** Puts a copy at the root of the bucket under the file's name. A taken name fails with 409 unless replace is set. Admins only. */
  saveToBucket: (id: string, replace: boolean) => request<{ name: string }>(`${fileUrl(id)}/save${replace ? "?replace=1" : ""}`, { method: "POST" }),
};
