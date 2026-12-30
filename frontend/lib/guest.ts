// The files of a guest. They stay in this browser (guest-db.ts); when one has
// to be worked on, it goes to POST /api/guest with the request, and the
// backend answers with the result and what changed, keeping nothing. No token
// is ever sent.

import { ApiError, apiError, converted, fileUrl, saveBlob, UNREACHABLE, uploadToolBody, type FileStore, type Page, type StoredFile, type WordDoc } from "./api";
import { fileKind } from "./files";
import { displayName } from "./format";
import { apply, read, replace, scan } from "./guest-db";
import { askingToBreak } from "./signed";

/** What the backend takes in one guest request (maxGuestRequest), checked here to say so clearly. */
const MAX_SENT = 64 << 20;

const PDF_ID = /^\d+-[A-Za-z0-9._-]+\.pdf$/;
const DOC_KEY = /^docs\/(\d+-[A-Za-z0-9._-]+\.docx)\.json$/;

const docKey = (id: string) => `docs/${id}.json`;
const picturePrefix = (id: string) => `docs/${id}/`;

const missing = () => new ApiError("That file isn’t in this browser.", 404);

/** The stored data of each key. A missing one is a 404, as on the server. */
function need(keys: string[]) {
  return Promise.all(
    keys.map(async (key): Promise<[string, Blob]> => {
      const entry = await read(key);
      if (!entry) throw missing();
      return [key, entry.data];
    }),
  );
}

/** Every key a file is made of: a PDF is one, a document is its text and its pictures. */
async function keysOf(id: string) {
  if (fileKind(id) === "pdf") return [id];
  const pictures = await scan(picturePrefix(id));
  return [docKey(id), ...pictures.map(([key]) => key)];
}

/**
 * Runs one backend request on the files it needs, keeps what it changed and
 * returns its response. A request to a tool names it, so the backend can let
 * it in before reading it.
 */
async function run(method: string, path: string, keys: string[], body?: Blob | string, tool?: string): Promise<Blob> {
  const files = await need(keys);
  const sent = files.reduce((total, [, data]) => total + data.size, body ? new Blob([body]).size : 0);
  if (sent > MAX_SENT) throw new Error("That’s more than can be worked on without an account. Try smaller files.");

  const form = new FormData();
  form.set("method", method);
  if (body !== undefined) form.set("body", new Blob([body]), "body");
  for (const [key, data] of files) form.set(`file:${key}`, data, "file");

  // The status of the answer is that of the request inside.
  const res = await askingToBreak(`/api${path}`, async (target) => {
    form.set("path", target);
    let res: Response;
    try {
      res = await fetch(tool ? `/api/guest?tool=${encodeURIComponent(tool)}` : "/api/guest", { method: "POST", body: form });
    } catch {
      throw new Error(UNREACHABLE);
    }
    if (!res.ok) throw await apiError(res);
    return res;
  });

  let result = new Blob();
  let deletes: string[] = [];
  const writes: [string, Blob][] = [];
  for (const [name, value] of await res.formData()) {
    if (name === "deleted") deletes = JSON.parse(String(value));
    else if (value instanceof Blob) {
      if (name === "result") result = value;
      else writes.push([name.slice("file:".length), value]);
    }
  }
  if (writes.length > 0 || deletes.length > 0) await apply(writes, deletes);
  return result;
}

const json = async <T>(response: Promise<Blob>) => JSON.parse(await (await response).text()) as T;

export const guestStore: FileStore = {
  // The same files the server would list, in the same order: PDFs then documents, newest first.
  list: async () => {
    const entries = [...(await scan())].reverse(); // ids start with a timestamp
    const file = (id: string, size: number, updated: string): StoredFile => ({ id, name: displayName(id), size, updated });
    const pdfs = entries.filter(([key]) => PDF_ID.test(key)).map(([key, { data, updated }]) => file(key, data.size, updated));
    const docs = entries.flatMap(([key, { data, updated }]) => {
      const id = DOC_KEY.exec(key)?.[1];
      if (!id) return [];
      // A document's size counts its pictures, as the file it downloads as will.
      const size = entries.reduce((total, [k, e]) => (k.startsWith(picturePrefix(id)) ? total + e.data.size : total), data.size);
      return [file(id, size, updated)];
    });
    return [...pdfs, ...docs];
  },
  upload: (file) => json<StoredFile>(run("POST", `/pdfs?name=${encodeURIComponent(file.name)}`, [], file)),
  pages: async (id) => (await json<{ pages: Page[] }>(run("GET", `/pdfs/${id}/pages`, [id]))).pages,
  download: async (id) => {
    const data =
      fileKind(id) === "docx"
        ? await run("GET", `/docs/${id}/download`, await keysOf(id))
        : new Blob([(await need([id]))[0][1]], { type: "application/pdf" });
    saveBlob(data, displayName(id));
  },
  convert: async (id, to) =>
    converted(await json(run("POST", `/pdfs/${id}/convert?to=${encodeURIComponent(to)}`, [id], undefined, `convert/${to}`))),
  split: (id, how) => json<StoredFile[]>(run("POST", `/pdfs/${id}/split`, [id], JSON.stringify(how))),
  combine: (id, sources) => json<StoredFile>(run("POST", `/pdfs/${id}/combine`, [id, ...sources], JSON.stringify({ sources }))),
  runTool: (pdfId, tool, options) => json(run("POST", `/pdfs/${pdfId}/tools/${tool}`, [pdfId], options && JSON.stringify(options), tool)),
  runUploadTool: (tool, file, options) =>
    json(run("POST", `/tools/${tool}?name=${encodeURIComponent(file.name)}`, [], uploadToolBody(file, options), tool)),
  doc: async (id) => {
    const [[, text]] = await need([docKey(id)]);
    return JSON.parse(await text.text()) as WordDoc;
  },
  // One transaction, so a save started as the page is hidden or closed has a
  // chance to finish. A document deleted or renamed meanwhile stays gone.
  saveDoc: async (id, doc) => {
    const text = new Blob([JSON.stringify(doc)], { type: "application/json" });
    if (!(await replace(docKey(id), text))) throw missing();
  },
  docPicture: (id, name) => picturePrefix(id) + name,
  picture: async (key) => {
    const [[, data]] = await need([key]);
    return new Blob([data], { type: key.endsWith(".png") ? "image/png" : "image/jpeg" });
  },
  rename: async (id, name) => json<StoredFile>(run("PATCH", fileUrl(id), await keysOf(id), JSON.stringify({ name }))),
  remove: async (id) => apply([], await keysOf(id)),
};
