"use client";

import { Plus } from "lucide-react";
import { QUESTIONS } from "./content";
import { useAnchor } from "./use-anchor";

/** One question open at a time, on the platform's own <details>. */
export function Faq() {
  // A link to a question opens it.
  useAnchor("faq-", (id) => {
    const details = document.getElementById(`faq-${id}`);
    if (details instanceof HTMLDetailsElement) details.open = true;
  });

  return (
    <div className="divide-y border-y">
      {QUESTIONS.map(({ id, question, answer }, i) => (
        <details key={id} id={`faq-${id}`} name="faq" open={i === 0} className="group">
          <summary className="flex cursor-pointer list-none items-center gap-4 rounded-icon py-5 text-base font-semibold outline-none focus-visible:ring-3 focus-visible:ring-ring [&::-webkit-details-marker]:hidden">
            <span className="min-w-0 flex-1">{question}</span>
            <span aria-hidden="true" className="grid size-10 shrink-0 place-items-center rounded-full border bg-muted">
              <Plus className="size-4 transition-transform group-open:rotate-45 motion-reduce:transition-none" />
            </span>
          </summary>
          <p className="max-w-3xl pb-6 leading-relaxed text-muted-foreground">{answer}</p>
        </details>
      ))}
    </div>
  );
}
