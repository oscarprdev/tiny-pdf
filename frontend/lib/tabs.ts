// The PDFs opened as tabs. A tab stays when its PDF is left, so the user can
// jump back to it; it only goes when it is closed. Kept in localStorage and
// read through useSyncExternalStore, so every component shows the same list.

const KEY = "tinypdf.tabs";
const EMPTY: readonly string[] = [];

let tabs: readonly string[] | null = null;
const listeners = new Set<() => void>();
let discarded = false; // the page is being left: nothing may name a file in them again

function load(): readonly string[] {
  if (tabs) return tabs;
  try {
    const stored: unknown = JSON.parse(localStorage.getItem(KEY) ?? "[]");
    tabs = Array.isArray(stored) ? stored.filter((t): t is string => typeof t === "string") : EMPTY;
  } catch {
    tabs = EMPTY;
  }
  return tabs;
}

function set(next: readonly string[]) {
  if (discarded) return;
  tabs = next;
  try {
    localStorage.setItem(KEY, JSON.stringify(next));
  } catch {
    // storage is full or blocked: the tabs last until the page is closed
  }
  listeners.forEach((l) => l());
}

export function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => void listeners.delete(listener);
}

export const getTabs = () => load();
export const getServerTabs = () => EMPTY;

export function openTab(id: string) {
  if (!load().includes(id)) set([...load(), id]);
}

/** A renamed file gets a new id; its tab keeps its place. */
export function renameTab(from: string, to: string) {
  if (load().includes(from)) set(load().map((t) => (t === from ? to : t)));
}

/** Closes a tab and returns the tab to show instead, or null for the overview. */
export function closeTab(id: string): string | null {
  const before = load();
  const at = before.indexOf(id);
  set(before.filter((t) => t !== id));
  const after = load();
  return after[Math.min(at, after.length - 1)] ?? null;
}

export const clearTabs = () => set(EMPTY);

/** Empties the tabs for good, even if work still running on this page asks for one. */
export function discardTabs() {
  clearTabs();
  discarded = true;
}
