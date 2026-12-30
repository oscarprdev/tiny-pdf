"use client";

import { useCallback, type RefObject } from "react";
import { useSession } from "@/components/auth/session";
import { PicturesNotice } from "@/components/pictures-notice";
import type { WordDoc } from "@/lib/api";
import { renderBlocks } from "@/lib/doc-dom";
import { usePictures } from "@/lib/use-pictures";

interface Props {
  id: string;
  doc: WordDoc;
  sheet: RefObject<HTMLDivElement | null>; // the element, for whoever reads the text back
  onEdit: () => void;
  onLeave: () => void;
}

/**
 * The text of a document on a white sheet, editable. The page is filled once,
 * from the document that was loaded; the browser edits its DOM from then on,
 * so React never renders over what the user typed.
 */
export function DocSheet({ id, doc, sheet, onEdit, onLeave }: Props) {
  const { store } = useSession();
  const attach = useCallback(
    (el: HTMLDivElement | null) => {
      if (!el) return; // sheet keeps the element after it unmounts, so a last save can still read it
      sheet.current = el;
      renderBlocks(el, doc.blocks ?? [], (name) => store.docPicture(id, name));
      document.execCommand("defaultParagraphSeparator", false, "p"); // Enter makes a <p>, not a <div>
    },
    [id, doc, sheet, store],
  );

  const { failure, retry } = usePictures(sheet, store.picture);

  return (
    <>
      <PicturesNotice failure={failure} onRetry={retry} />
      <div
        ref={attach}
        role="textbox"
        aria-multiline="true"
        aria-label="Document text"
        contentEditable
        spellCheck
        tabIndex={0}
        onInput={onEdit}
        onBlur={onLeave}
        onPaste={(e) => {
          // Pasted pages bring their own fonts and colors; only the text comes in.
          e.preventDefault();
          document.execCommand("insertText", false, e.clipboardData.getData("text/plain"));
        }}
        className="doc-sheet mx-auto w-full max-w-[860px] rounded-xs px-[clamp(1.5rem,6vw,4.5rem)] py-[clamp(2rem,6vw,4rem)] shadow-2xl shadow-black/40 focus-visible:ring-3 focus-visible:ring-ring/50"
      />
    </>
  );
}
