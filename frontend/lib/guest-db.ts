// A guest's files live in this browser's IndexedDB, under the same keys the
// backend's storage uses: "<id>.pdf", "docs/<id>.json", "docs/<id>/<picture>".

export interface Entry {
  data: Blob;
  updated: string;
}

const DATABASE = "tinypdf-guest";
const STORE = "files";

let opening: Promise<IDBDatabase> | null = null;

function open() {
  opening ??= new Promise<IDBDatabase>((resolve, reject) => {
    const request = indexedDB.open(DATABASE, 1);
    request.onupgradeneeded = () => request.result.createObjectStore(STORE);
    request.onsuccess = () => resolve(request.result);
    request.onerror = () => {
      opening = null; // the next call tries again
      reject(new Error("This browser won’t keep files for tiny-pdf. Check its storage settings, or sign in."));
    };
  });
  return opening;
}

/** Runs work in one transaction, and resolves once all of it is committed. */
async function transaction<T>(mode: IDBTransactionMode, work: (store: IDBObjectStore) => () => T): Promise<T> {
  const db = await open();
  return new Promise<T>((resolve, reject) => {
    const tx = db.transaction(STORE, mode);
    const result = work(tx.objectStore(STORE));
    tx.oncomplete = () => resolve(result());
    tx.onabort = () => reject(new Error("Couldn’t use this browser’s storage. Free up some space and try again."));
  });
}

export const read = (key: string) =>
  transaction("readonly", (store) => {
    const request = store.get(key);
    return () => request.result as Entry | undefined;
  });

/** Every key that starts with prefix, with its entry, in key order. */
export const scan = (prefix = "") =>
  transaction("readonly", (store) => {
    const range = prefix ? IDBKeyRange.bound(prefix, `${prefix}\uffff`) : null;
    const keys = store.getAllKeys(range);
    const entries = store.getAll(range);
    return () => keys.result.map((key, i) => [String(key), entries.result[i] as Entry] as const);
  });

/** Replaces the data of a key only if it is there, in one transaction. False when it isn't. */
export const replace = (key: string, data: Blob) =>
  transaction("readwrite", (store) => {
    let found = false;
    const request = store.getKey(key);
    request.onsuccess = () => {
      found = request.result !== undefined;
      if (found) store.put({ data, updated: new Date().toISOString() } satisfies Entry, key);
    };
    return () => found;
  });

/** Writes and deletes together: either all of it happens or none of it. */
export const apply = (writes: [string, Blob][], deletes: string[]) =>
  transaction("readwrite", (store) => {
    const updated = new Date().toISOString();
    for (const [key, data] of writes) store.put({ data, updated } satisfies Entry, key);
    for (const key of deletes) store.delete(key);
    return () => undefined;
  });
