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

// How far out of sight a row's pictures are already asked for.
const NEAR = "200px";

/**
 * Shows the pictures under root. Each element there with data-picture gets an
 * object URL of what load answers for it, and a picture used twice is fetched
 * once. The URLs last as long as the component, so a picture that the browser's
 * undo brings back still shows.
 *
 * With rows, a selector, root is a list that scrolls, and a picture is only
 * fetched when the row around it is in sight or near.
 */
export function usePictures(root: RefObject<HTMLElement | null>, load: Load, rows?: string) {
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
    const queue = new Set<string>(); // in the order asked for
    const taken = new Set<string>(); // fetched, being fetched or failed
    const near = new Set<Element>(); // the rows in sight or near it
    let workers = 0;
    const show = async () => {
      workers++;
      for (const ref of queue) {
        if (leaving.signal.aborted) return;
        queue.delete(ref);
        const elements = wanted.get(ref) ?? [];
        // Scrolled past while waiting its turn: it is queued again when it comes back.
        if (rows && !elements.some((el) => near.has(el.closest(rows)!))) continue;
        taken.add(ref);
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
      workers--;
    };
    const start = () => {
      while (workers < AT_ONCE && queue.size > 0) void show();
    };

    let watcher: IntersectionObserver | undefined;
    if (!rows) {
      for (const ref of wanted.keys()) queue.add(ref);
      start();
    } else {
      const inRow = new Map<Element, string[]>();
      for (const [ref, elements] of wanted) {
        for (const el of elements) {
          const row = el.closest(rows);
          if (row) inRow.set(row, [...(inRow.get(row) ?? []), ref]);
        }
      }
      watcher = new IntersectionObserver(
        (entries) => {
          for (const { target, isIntersecting } of entries) {
            if (!isIntersecting) {
              near.delete(target);
              continue;
            }
            near.add(target);
            for (const ref of inRow.get(target) ?? []) if (!taken.has(ref)) queue.add(ref);
          }
          start();
        },
        { root: root.current, rootMargin: NEAR },
      );
      for (const row of inRow.keys()) watcher.observe(row);
    }
    return () => {
      leaving.abort();
      watcher?.disconnect();
    };
  }, [root, load, rows, attempt]);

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
