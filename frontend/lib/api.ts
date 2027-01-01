import { forget, token, type AuthConfig } from "./auth";
import { fileKind } from "./files";
import { displayName } from "./format";
import { leave } from "./leave";
import { askingToBreak } from "./signed";
import type { ToolSupport } from "./tools";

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

/** What a tool made: new files, something to tell, or both. */
export interface ToolResult<Info = unknown> {
  files: StoredFile[];
  info?: Info;
}

/** The one file a tool made. None is a failure, so it never looks like it worked. */
export function madeFile({ files }: ToolResult): StoredFile {
  if (!files[0]) throw new Error("No file was made. Try again.");
  return files[0];
}

// A format made by a tool answers like one; Word answers the file itself.
export const converted = (made: StoredFile | ToolResult) => ("files" in made ? madeFile(made) : made);

/** What a tool that works on a sent file takes: its options on the first line, then the file. */
export const uploadToolBody = (file: File, options: object = {}) => new Blob([JSON.stringify(options), "\n", file]);

/** What the signed-in user may do beyond their own files, as the backend says. */
export interface Access {
  admin: boolean;
  save: boolean; // Save can put a copy of a file in the bucket
}

export const NO_ACCESS: Access = { admin: false, save: false };

/** API version this UI needs; must match Version in backend/internal/api. */
export const BACKEND_VERSION = 29;

export const errorText = (e: unknown) => (e instanceof Error ? e.message : String(e));

/** A request the backend turned down, with its HTTP status. */
export class ApiError extends Error {
  status: number;
  body: { error?: string; unconfirmed?: boolean }; // what the backend itself said, empty from a proxy
  constructor(message: string, status: number, body: ApiError["body"] = {}) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.body = body;
  }
}

/** True when the backend has no such file: it was deleted, or the address is wrong. */
export const isNotFound = (e: unknown) => e instanceof ApiError && e.status === 404;

/** True when the pages of a PDF can't be shown because it is protected. */
export const isProtected = (e: unknown) => e instanceof ApiError && e.status === 423;

export const UNREACHABLE = "Can’t reach the server. Check your connection and try again.";

/** What to say when an answer gives no reason of its own, as one from a proxy does. */
function reason(status: number) {
  if (status === 413) return "That’s too large for the server.";
  if (status === 429) return "Too many requests. Wait a moment and try again.";
  if (status >= 502 && status <= 504) return "The server isn’t answering. Try again in a moment.";
  return "Something went wrong. Try again.";
}

/** The error of a request the backend turned down, with the reason it gave. */
export async function apiError(res: Response) {
  const body = await res.json().catch(() => ({}));
  return new ApiError(body.error ?? reason(res.status), res.status, body);
}

/**
 * The token this page was opened with, and the only one it ever sends: work
 * still running after a sign-out can't go on in the account that comes next.
 */
export const pageToken = typeof window === "undefined" ? "" : token();

/** A request with the token of the session. One the backend turns down is thrown. */
async function send(path: string, init: RequestInit = {}): Promise<Response> {
  const headers = new Headers(init.headers);
  if (pageToken) headers.set("Authorization", `Bearer ${pageToken}`);
  let res: Response;
  try {
    res = await fetch(`/api${path}`, { ...init, headers });
  } catch {
    throw new Error(UNREACHABLE);
  }
  if (res.status === 401 && pageToken) {
    // A token already gone or replaced was signed out on purpose, and a request
    // still on its way then must not claim the session ended.
    const ended = token() === pageToken;
    if (ended) forget(); // never another tab's newer one
    leave(ended ? "session-ended" : undefined);
  }
  if (!res.ok) throw await apiError(res);
  return res;
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await askingToBreak(path, (target) => send(target, init));
  return res.status === 204 ? (undefined as T) : res.json();
}

// The token only travels in a header, which the browser can't add to what it
// loads by itself. So downloads and pictures are fetched here, and handed to
// the browser as object URLs.
async function fetchBlob(path: string, signal?: AbortSignal): Promise<Blob> {
  const res = await send(path, { signal });
  try {
    return await res.blob();
  } catch {
    throw new Error(UNREACHABLE); // cut off halfway
  }
}

// The address of each picture of a page is moved out of href, where the browser
// would ask for it at once, to data-picture, where usePictures finds it. The
// text of a page is escaped, so only real markup can match.
const holdPictures = (pages: Page[]): Page[] =>
  pages.map((p) => ({ ...p, svg: p.svg.replace(/<image href="(\/api\/[^"]*\/images\/\d+)"/g, '<image data-picture="$1"') }));

export type SplitHow = { mode: "pages" } | { mode: "ranges"; ranges: string };

/**
 * What the UI does with files, wherever they are kept: on the server for
 * someone signed in (serverStore, below), in the browser for a guest (guest.ts).
 */
export interface FileStore {
  /** The PDFs, the documents made from them and the files they were converted to. */
  list(): Promise<StoredFile[]>;
  upload(file: File): Promise<StoredFile>;
  /** The pages of a PDF. A picture is either inside the SVG, or named by data-picture for picture() to fetch. */
  pages(id: string): Promise<Page[]>;
  /** Saves a file to the computer, a document as its .docx file. */
  download(id: string): Promise<void>;
  /** Makes a new file of another format from a PDF. The PDF stays as it is. */
  convert(id: string, to: string): Promise<StoredFile>;
  /** Makes new PDFs from some pages of a PDF: one for each page, or one for each range like "1-3, 5". The PDF stays as it is. */
  split(id: string, how: SplitHow): Promise<StoredFile[]>;
  /** Makes a new PDF from a PDF followed by others, in the order given. None of them changes. */
  combine(id: string, sources: string[]): Promise<StoredFile>;
  /** Runs a backend tool on a PDF. The PDF stays as it is. A password goes in the options, never anywhere else. */
  runTool<Info = unknown>(pdfId: string, tool: string, options?: object): Promise<ToolResult<Info>>;
  /** Runs a backend tool that works on a file sent to it. A password goes in the options here too. */
  runUploadTool<Info = unknown>(tool: string, file: File, options?: object): Promise<ToolResult<Info>>;
  doc(id: string): Promise<WordDoc>;
  saveDoc(id: string, doc: WordDoc): Promise<void>;
  /** What to ask picture() for to get a picture of a document. */
  docPicture(id: string, name: string): string;
  /** The bytes of a picture named by pages() or docPicture(). */
  picture(ref: string, signal: AbortSignal): Promise<Blob>;
  /** Gives a PDF or a document a new name. Its id changes with it. */
  rename(id: string, name: string): Promise<StoredFile>;
  remove(id: string): Promise<void>;
}

/** Has the browser save data as a file of that name. */
export function saveBlob(data: Blob, name: string) {
  const url = URL.createObjectURL(data);
  const link = document.createElement("a");
  link.href = url;
  link.download = name;
  document.body.append(link);
  link.click();
  link.remove();
  setTimeout(() => URL.revokeObjectURL(url), 60_000); // the browser reads it after the click returns
}

/** Where a file lives in the API: PDFs under /pdfs, documents under /docs, and what is only downloaded under /files. */
export function fileUrl(id: string) {
  const kind = fileKind(id);
  return `${kind === "docx" ? "/docs" : kind === "pdf" ? "/pdfs" : "/files"}/${id}`;
}

/** Where the bytes of a file are: a document's .docx is written when it is asked for. */
const downloadUrl = (id: string) => `${fileUrl(id)}${fileKind(id) === "docx" ? "/download" : ""}`;

const sendJson = (method: string, body: unknown): RequestInit => ({
  method,
  body: JSON.stringify(body),
  headers: { "Content-Type": "application/json" },
});

/** The files of someone signed in, or of everyone when the backend needs no sign-in. */
export const serverStore: FileStore = {
  list: async () => {
    const lists = await Promise.all(["/pdfs", "/docs", "/files"].map((path) => request<StoredFile[]>(path)));
    return lists.flat();
  },
  upload: (file) =>
    request<StoredFile>(`/pdfs?name=${encodeURIComponent(file.name)}`, {
      method: "POST",
      body: file,
      headers: { "Content-Type": "application/pdf" },
    }),
  pages: async (id) => holdPictures((await request<{ pages: Page[] }>(`/pdfs/${id}/pages`)).pages),
  download: async (id) => saveBlob(await fetchBlob(downloadUrl(id)), displayName(id)),
  convert: async (id, to) => converted(await request(`/pdfs/${id}/convert?to=${encodeURIComponent(to)}`, { method: "POST" })),
  split: (id, how) => request<StoredFile[]>(`/pdfs/${id}/split`, sendJson("POST", how)),
  combine: (id, sources) => request<StoredFile>(`/pdfs/${id}/combine`, sendJson("POST", { sources })),
  runTool: (pdfId, tool, options) => request(`/pdfs/${pdfId}/tools/${tool}`, options ? sendJson("POST", options) : { method: "POST" }),
  runUploadTool: (tool, file, options) =>
    request(`/tools/${tool}?name=${encodeURIComponent(file.name)}`, { method: "POST", body: uploadToolBody(file, options) }),
  doc: (id) => request<WordDoc>(`/docs/${id}`),
  saveDoc: async (id, doc) => {
    await request<StoredFile>(`/docs/${id}`, sendJson("PUT", doc));
  },
  docPicture: (id, name) => `/api/docs/${id}/images/${name}`,
  picture: (ref, signal) => fetchBlob(ref.replace(/^\/api/, ""), signal),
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
      tools: (body.tools ?? {}) as Record<string, ToolSupport>,
    };
  },
  me: () => request<Access>("/me"),
  /** Deletes the signed-in user's files and their account, with the token from startAccountDeletion. */
  deleteAccount: (token: string) => request<void>("/me/delete-account", sendJson("POST", { token })),
  /** Puts a copy at the root of the bucket under the file's name. A taken name fails with 409 unless replace is set. Admins only. */
  saveToBucket: (id: string, replace: boolean) => request<{ name: string }>(`${fileUrl(id)}/save${replace ? "?replace=1" : ""}`, { method: "POST" }),
};
