"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { useSession } from "@/components/auth/session";
import { errorText, type DocBlock } from "@/lib/api";

export type SaveState = "saved" | "unsaved" | "saving" | "error";

const DELAY = 800; // ms of quiet after the last edit before it is saved

/**
 * Saves a document a moment after it stops changing, one request at a time.
 * touch() says the text changed; flush() saves now and tells whether it is
 * saved. The text is read when the save starts, so a slow save never sends
 * old text. It also saves when the tab is hidden and when the editor goes.
 */
export function useAutosave(id: string, source: string, read: () => DocBlock[] | null) {
  const { store } = useSession();
  const [state, setState] = useState<SaveState>("saved");
  const [error, setError] = useState("");
  const timer = useRef(0);
  const dirty = useRef(false);
  const queue = useRef<Promise<boolean>>(Promise.resolve(true));

  const flush = useCallback((): Promise<boolean> => {
    window.clearTimeout(timer.current);
    if (!dirty.current) return queue.current;
    dirty.current = false;
    setState("saving");
    queue.current = queue.current.then(async () => {
      const blocks = read();
      if (!blocks) return true;
      try {
        await store.saveDoc(id, { source, blocks });
        setState(dirty.current ? "unsaved" : "saved");
        return true;
      } catch (e) {
        dirty.current = true;
        setError(errorText(e));
        setState("error");
        return false;
      }
    });
    return queue.current;
  }, [store, id, source, read]);

  const touch = useCallback(() => {
    dirty.current = true;
    setState((s) => (s === "saving" ? s : "unsaved"));
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => void flush(), DELAY);
  }, [flush]);

  useEffect(() => {
    const hide = () => document.visibilityState === "hidden" && void flush();
    document.addEventListener("visibilitychange", hide);
    return () => {
      document.removeEventListener("visibilitychange", hide);
      void flush(); // the editor is leaving: nothing typed is lost
    };
  }, [flush]);

  return { state, error, touch, flush };
}
