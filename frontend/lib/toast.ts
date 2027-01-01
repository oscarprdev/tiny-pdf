// Short messages over the app: what failed, or what happened. Kept in a store of
// the page and read through useSyncExternalStore, like the tabs, so anything can
// raise one and every <Toaster> shows the same list.

export interface Toast {
  key: string; // a toast replaces the one with the same key
  kind: "error" | "info"; // errors stay until dismissed, the rest go by themselves
  title: string;
  message?: string;
  action?: { label: string; run: () => void };
}

export type ShownToast = Toast & { id: number };

const STAY = 6000; // ms an info toast stays
const EMPTY: readonly ShownToast[] = [];

let toasts = EMPTY;
let shown = 0;
const listeners = new Set<() => void>();
const timers = new Map<string, number>();

function set(next: readonly ShownToast[]) {
  toasts = next;
  listeners.forEach((listener) => listener());
}

export function toast(t: Toast) {
  set([...toasts.filter((other) => other.key !== t.key), { ...t, id: ++shown }]);
  resume(t.key);
}

export function dismiss(key: string) {
  hold(key);
  if (toasts.some((t) => t.key === key)) set(toasts.filter((t) => t.key !== key));
}

/** Keeps an info toast from going while it is read. */
export function hold(key: string) {
  window.clearTimeout(timers.get(key));
  timers.delete(key);
}

/** Starts the time of an info toast over. */
export function resume(key: string) {
  hold(key);
  if (toasts.some((t) => t.key === key && t.kind === "info")) {
    timers.set(key, window.setTimeout(() => dismiss(key), STAY));
  }
}

export function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => void listeners.delete(listener);
}

export const getToasts = () => toasts;
export const getServerToasts = () => EMPTY;
