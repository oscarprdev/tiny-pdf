"use client";

import { useCallback } from "react";
import { api, type WordDoc } from "@/lib/api";
import { renderBlocks } from "@/lib/doc-dom";

/**
 * The text of a document on a white sheet. The page is filled once, from the
 * document that was loaded; it is the browser's own DOM from then on, so React
 * never re-renders over what the reader sees.
 */
export function DocSheet({ id, doc }: { id: string; doc: WordDoc }) {
  const fill = useCallback(
    (el: HTMLDivElement) => renderBlocks(el, doc.blocks ?? [], (name) => api.docImageUrl(id, name)),
    [id, doc],
  );
  return <div ref={fill} role="document" aria-label="Document text" className="doc-sheet mx-auto w-full max-w-[860px] rounded-xs px-[clamp(1.5rem,6vw,4.5rem)] py-[clamp(2rem,6vw,4rem)] shadow-2xl shadow-black/40" />;
}
