"use client";

import { useCallback, useEffect, useRef, useState, type RefObject } from "react";
import { ApiError } from "./api";

type Load = (ref: string, signal: AbortSignal) => Promise<Blob>;

/** "failed": asking again may help. "unshowable": it won't, the picture itself is the trouble. */
export type PicturesFailure = "none" | "failed" | "unshowable";

// The backend works on one picture of a PDF at a time for each user, and turns
// down what waits too long: asking for more at once only fills that queue.
const AT_ONCE = 2;

const WAITS = [1000, 3000, 8000]; // ms before each new try

/** Whether the same request may work later: the server was busy or out of reach. */
const passing = (e: unknown) => !(e instanceof ApiError) || e.status === 429 || e.status >= 500;

async function fetchPicture(load: Load, ref: string, signal: AbortSignal) {
  for (let tries = 0; ; tries++) {
    try {
      return await load(ref, signal);
    } catch (e) {
      if (signal.aborted || !passing(e) || tries === WAITS.length) throw e;
      await new Promise((done) => setTimeout(done, WAITS[tries]));
    }
  }
}

/**
 * Shows the pictures under root. Each element there with data-picture gets an
 * object URL of what load answers for it, and a picture used twice is fetched
 * once. The URLs last as long as the component, so a picture that the browser's
 * undo brings back still shows.
 */
export function usePictures(root: RefObject<HTMLElement | null>, load: Load) {
  const urls = useRef(new Map<string, string>());
  const [failure, setFailure] = useState<PicturesFailure>("none");
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    const leaving = new AbortController();
    const wanted = new Map<string, Element[]>();
    for (const el of root.current?.querySelectorAll("[data-picture]") ?? []) {
      const ref = el.getAttribute("data-picture") ?? "";
      wanted.set(ref, [...(wanted.get(ref) ?? []), el]);
    }
    const queue = [...wanted];
    const show = async () => {
      for (let next = queue.shift(); next && !leaving.signal.aborted; next = queue.shift()) {
        const [ref, elements] = next;
        try {
          let url = urls.current.get(ref);
          if (!url) {
            const picture = await fetchPicture(load, ref, leaving.signal);
            if (leaving.signal.aborted) return; // a URL made now would never be revoked
            url = URL.createObjectURL(picture);
            urls.current.set(ref, url);
          }
          for (const el of elements) el.setAttribute(el instanceof HTMLImageElement ? "src" : "href", url);
        } catch (e) {
          if (leaving.signal.aborted) return;
          // One that may still work wins: it is what "Try again" is for.
          setFailure((was) => (passing(e) || was === "failed" ? "failed" : "unshowable"));
        }
      }
    };
    for (let i = 0; i < AT_ONCE; i++) void show();
    return () => leaving.abort();
  }, [root, load, attempt]);

  useEffect(() => {
    const made = urls.current;
    return () => {
      for (const url of made.values()) URL.revokeObjectURL(url);
      made.clear();
    };
  }, []);

  const retry = useCallback(() => {
    setFailure("none");
    setAttempt((n) => n + 1);
  }, []);

  return { failure, retry };
}
