// Debounces form edits into one PUT per pause, and runs saves in order so
// an older request can never overwrite a newer value.

type Saver = (id: string, values: Record<string, string>) => unknown;

let timer: ReturnType<typeof setTimeout> | undefined;
let pendingId = "";
let pending: Record<string, string> = {};
let saver: Saver | undefined;
let chain: Promise<unknown> = Promise.resolve();

export function queueEdit(id: string, name: string, value: string, save: Saver, delay = 300) {
  if (pendingId && pendingId !== id) flushEdits();
  pendingId = id;
  pending[name] = value;
  saver = save;
  clearTimeout(timer);
  timer = setTimeout(flushEdits, delay);
}

export function flushEdits(): Promise<unknown> {
  clearTimeout(timer);
  if (pendingId && saver) {
    const [id, values, save] = [pendingId, pending, saver];
    pendingId = "";
    pending = {};
    chain = chain.then(() => save(id, values)).catch(() => {});
  }
  return chain;
}
