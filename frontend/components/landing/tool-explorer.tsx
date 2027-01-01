"use client";

import { ArrowRight, Check } from "lucide-react";
import { useState } from "react";
import { IconChip } from "@/components/ui/icon-chip";
import { APP_HOME } from "@/lib/files";
import { TOOL_ENTRIES } from "./content";
import { TextLink } from "./primitives";
import { useAnchor } from "./use-anchor";

/** The tools as a list of radio rows, and the chosen one in detail beside it. */
export function ToolExplorer() {
  const [picked, setPicked] = useState(TOOL_ENTRIES[0].id);
  useAnchor("tool-", setPicked);
  const chosen = TOOL_ENTRIES.find((t) => t.id === picked) ?? TOOL_ENTRIES[0];

  return (
    <div className="grid items-start gap-8 lg:grid-cols-[3fr_2fr] lg:gap-14">
      <fieldset className="divide-y border-b">
        <legend className="sr-only">Choose a tool to read about</legend>
        {TOOL_ENTRIES.map(({ id, name, icon }) => (
          <label
            key={id}
            id={`tool-${id}`}
            className="group flex cursor-pointer items-center gap-4 rounded-tile px-2 py-4 transition-colors hover:bg-accent/60 has-checked:bg-card has-focus-visible:ring-3 has-focus-visible:ring-ring sm:px-4"
          >
            <input type="radio" name="landing-tool" value={id} checked={chosen.id === id} onChange={() => setPicked(id)} className="sr-only" />
            <IconChip icon={icon} className="size-8" />
            <span className="min-w-0 flex-1 font-serif text-xl sm:text-2xl">{name}</span>
            <span
              aria-hidden="true"
              className="grid size-10 shrink-0 place-items-center rounded-full border border-input group-has-checked:border-cream group-has-checked:bg-cream group-has-checked:text-cream-foreground"
            >
              <ArrowRight className="size-4 rtl:rotate-180" />
            </span>
          </label>
        ))}
      </fieldset>

      <div aria-live="polite" className="flex flex-col gap-4 rounded-panel bg-cream p-6 text-cream-foreground sm:p-8">
        <span aria-hidden="true" className="grid size-9 place-items-center rounded-icon border border-cream-foreground/15">
          <chosen.icon className="size-4" />
        </span>
        <h3 className="text-2xl font-medium sm:text-3xl">{chosen.name}</h3>
        <p className="text-base">{chosen.text}</p>
        <ul className="flex flex-col gap-2 rounded-tile bg-muted p-4 text-foreground">
          {chosen.facts.map((fact) => (
            <li key={fact} className="flex items-start gap-3 rounded-icon bg-card p-3">
              <Check aria-hidden="true" className="mt-0.5 size-4 shrink-0" />
              {fact}
            </li>
          ))}
        </ul>
        <TextLink href={APP_HOME}>Try it in the app</TextLink>
      </div>
    </div>
  );
}
