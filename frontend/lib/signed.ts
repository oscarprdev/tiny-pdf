// A change to a signed PDF, or a new file made from it, breaks its signature:
// the backend answers 428 until the request says signed=break. Both stores send
// their requests through askingToBreak, and components/signed-dialog asks.

import { useSyncExternalStore } from "react";

const KEPT = "Nothing was made. The signed PDF is as it was.";

interface Question {
  id: number;
  answer: (ok: boolean) => void;
}

// Each request waits its own turn: one yes is for one file only.
let waiting: Question[] = [];
let asked = 0;
const listeners = new Set<() => void>();
const notify = () => listeners.forEach((listener) => listener());

function ask() {
  // Nobody to ask is a no.
  if (listeners.size === 0) return Promise.resolve(false);
  return new Promise<boolean>((resolve) => {
    const id = ++asked;
    const answer = (ok: boolean) => {
      if (!waiting.some((q) => q.id === id)) return; // answered before
      waiting = waiting.filter((q) => q.id !== id);
      resolve(ok);
      notify();
    };
    waiting = [...waiting, { id, answer }];
    notify();
  });
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
    // The dialog is gone, so what it was asking is cancelled.
    if (listeners.size === 0) for (const q of waiting) q.answer(false);
  };
}

/** The question to ask now, if any. */
export const useBreakQuestion = () =>
  useSyncExternalStore(
    subscribe,
    () => waiting[0] ?? null,
    () => null,
  );

/** Makes a request. One refused over a signature is made again with signed=break, if the person wants it. */
export async function askingToBreak<T>(path: string, request: (path: string) => Promise<T>): Promise<T> {
  try {
    return await request(path);
  } catch (e) {
    if (!(e instanceof Error && "status" in e && e.status === 428)) throw e;
    if (!(await ask())) throw new Error(KEPT);
    return request(`${path}${path.includes("?") ? "&" : "?"}signed=break`);
  }
}
