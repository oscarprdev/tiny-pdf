"use client";

import { ArrowRight } from "lucide-react";
import { useState } from "react";
import { IconChip } from "@/components/ui/icon-chip";
import { TOOL_ENTRIES } from "./content";
import { Shot } from "./primitives";
import { useAnchor } from "./use-anchor";

/** The tools as a list of radio rows, and the chosen one in detail beside it. */
export function ToolExplorer() {
  const [picked, setPicked] = useState(TOOL_ENTRIES[0].id);
  useAnchor("tool-", setPicked);
  const chosen = TOOL_ENTRIES.find((t) => t.id === picked) ?? TOOL_ENTRIES[0];

  return (
    <div className="grid items-start gap-8 lg:grid-cols-[2fr_3fr] lg:gap-14">
      <fieldset className="min-w-0 divide-y border-b">
        <legend className="sr-only">Choose a tool to read about</legend>
        {TOOL_ENTRIES.map(({ id, name, icon }) => (
          <label
            key={id}
            id={`tool-${id}`}
            className="group flex cursor-pointer items-center gap-4 px-2 py-2.5 transition-colors hover:rounded-tile hover:bg-accent/60 has-checked:rounded-tile has-checked:bg-card has-focus-visible:rounded-tile has-focus-visible:ring-3 has-focus-visible:ring-ring sm:px-4"
          >
            <input type="radio" name="landing-tool" value={id} checked={chosen.id === id} onChange={() => setPicked(id)} className="sr-only" />
            <IconChip icon={icon} className="size-8" />
            <span className="min-w-0 flex-1 font-serif text-xl">{name}</span>
            <span
              aria-hidden="true"
              className="grid size-8 shrink-0 place-items-center rounded-full border border-input group-has-checked:border-cream group-has-checked:bg-cream group-has-checked:text-cream-foreground"
            >
              <ArrowRight className="size-4 rtl:rotate-180" />
            </span>
          </label>
        ))}
      </fieldset>

      <div aria-live="polite" className="grid gap-6 rounded-panel bg-cream p-5 text-cream-foreground sm:grid-cols-2 sm:p-8">
        <div className="flex flex-col gap-4">
          <h3 className="text-2xl font-medium sm:text-3xl">{chosen.name}</h3>
          <p className="text-base">{chosen.text}</p>
          <ul className="flex list-disc flex-col gap-2 border-t border-cream-foreground/15 ps-5 pt-4">
            {chosen.facts.map((fact) => (
              <li key={fact}>{fact}</li>
            ))}
          </ul>
        </div>
        {/* A fixed height, so choosing a tool doesn't move the page: a long panel is cut at the bottom. */}
        <div className="h-96 overflow-hidden rounded-tile bg-muted sm:h-112">
          <Shot key={chosen.id} shot={chosen.shot} alt={chosen.alt} className="mx-auto max-w-80 outline-0" />
        </div>
      </div>
    </div>
  );
}
