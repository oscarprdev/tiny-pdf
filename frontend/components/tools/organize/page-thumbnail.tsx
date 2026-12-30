import { useCallback } from "react";
import type { Page } from "@/lib/api";

/**
 * A small drawing of a page. The same page can be on screen several times, here
 * and in the main view, so the ids inside each drawing get a prefix of their
 * own: a clip path must not resolve to the one of another copy.
 */
export function PageThumbnail({ page, rotate, prefix }: { page: Page; rotate: number; prefix: string }) {
  const draw = useCallback(
    (el: HTMLSpanElement | null) => {
      // The backend draws the page and escapes its text, so this is its own markup.
      if (el) el.innerHTML = page.svg.replace(/(id="|url\(#)(p\d+c\d+)/g, `$1${prefix}-$2`);
    },
    [page.svg, prefix],
  );
  const long = Math.max(page.width, page.height);

  return (
    // Off-screen drawings are not laid out or painted, which matters for long PDFs.
    <span aria-hidden="true" className="grid size-16 place-items-center overflow-hidden [content-visibility:auto]">
      <span
        ref={draw}
        className="pdf-page pointer-events-none block overflow-hidden rounded-xs bg-paper select-none"
        style={{ width: `${(page.width / long) * 100}%`, aspectRatio: `${page.width} / ${page.height}`, rotate: `${rotate}deg` }}
      />
    </span>
  );
}
