"use client";

import { TriangleAlert, X } from "lucide-react";
import { useState } from "react";
import { Button } from "@/components/ui/button";

const KEY = "tinypdf.earlier-files-notice"; // any value: dismissed in this browser

/**
 * Asks to check the PDFs made by Split or by removing a PDF before that was
 * fixed. The app can't tell which files those are, so everybody sees it until
 * they dismiss it. The focus then goes to the element named by `focusOnDismiss`.
 */
export function EarlierFilesNotice({ focusOnDismiss }: { focusOnDismiss: string }) {
  // Read while rendering: nothing under the sign-in gate is prerendered.
  const [dismissed, setDismissed] = useState(() => {
    try {
      return localStorage.getItem(KEY) !== null;
    } catch {
      return false;
    }
  });
  if (dismissed) return null;

  const dismiss = () => {
    // The button that has the focus goes away with the notice.
    document.getElementById(focusOnDismiss)?.focus();
    try {
      localStorage.setItem(KEY, "dismissed");
    } catch {
      // storage is full or blocked: it stays hidden until the overview is left
    }
    setDismissed(true);
  };

  return (
    <section aria-labelledby="earlier-files-heading" className="flex items-start gap-3 rounded-tile border bg-card p-4">
      <TriangleAlert aria-hidden="true" className="mt-1 size-4 shrink-0 text-muted-foreground" />
      <div className="flex min-w-0 flex-1 flex-col gap-2">
        <h2 id="earlier-files-heading" className="text-lg font-medium text-balance">
          Check PDFs made earlier by splitting or by removing a PDF
        </h2>
        <div className="flex max-w-prose flex-col gap-2 text-pretty text-muted-foreground">
          <p>This is about PDFs made with Split, and merged PDFs you removed a PDF from, before we fixed a problem with what they kept.</p>
          <p>
            They may still contain content from the pages or PDFs you left out, even if you don’t see it when you open them. Anyone who has the
            file might be able to find it.
          </p>
          <p>
            If that content is private, make the PDF again from the original files, and replace every copy you’ve saved or shared. Don’t start
            from the earlier PDF, and make again any PDF you created from it. For a merged PDF, merge only the files you want to keep.
          </p>
        </div>
      </div>
      <Button variant="ghost" size="icon-sm" aria-label="Dismiss notice" onClick={dismiss}>
        <X aria-hidden="true" />
      </Button>
    </section>
  );
}
