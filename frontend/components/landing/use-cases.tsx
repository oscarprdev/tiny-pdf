"use client";

import { ArrowLeft, ArrowRight, Briefcase, GraduationCap, House, Lightbulb, Presentation, Stamp, type LucideIcon } from "lucide-react";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import { IconChip } from "@/components/ui/icon-chip";

// Made up to show what the tools are for. Nobody said them.
const CASES: readonly { title: string; text: string; tools: string; icon: LucideIcon }[] = [
  {
    title: "A job application",
    text: "Merge a CV, a cover letter and certificates into one PDF, then compress it to make it lighter to send.",
    tools: "Merge · Compress",
    icon: Briefcase,
  },
  {
    title: "A rental contract",
    text: "Draw your signature on the last page and send the signed copy, keeping the unsigned one untouched.",
    tools: "Sign",
    icon: House,
  },
  {
    title: "A draft for review",
    text: "Stamp “Draft” across every page before sharing it, so nobody mistakes it for the final version.",
    tools: "Watermark",
    icon: Stamp,
  },
  {
    title: "Course notes",
    text: "Split a long reader into one PDF per chapter by typing page ranges.",
    tools: "Split",
    icon: GraduationCap,
  },
  {
    title: "A talk from a report",
    text: "Convert a report into slides with editable text, then finish them in your slide editor.",
    tools: "Convert · Sign in needed",
    icon: Presentation,
  },
];

/** One example at a time, moved only by its buttons. */
export function UseCases() {
  const [at, setAt] = useState(0);
  const { title, text, tools, icon: Icon } = CASES[at];
  const go = (by: number) => setAt((now) => (now + by + CASES.length) % CASES.length);

  return (
    <div role="group" aria-roledescription="carousel" aria-label="Example use cases" className="grid gap-10 lg:grid-cols-[3fr_2fr] lg:gap-14">
      <div className="flex flex-col justify-between gap-8">
        <div className="flex flex-col items-start gap-6">
          <Lightbulb aria-hidden="true" className="size-12 text-muted-foreground" strokeWidth={1.25} />
          <div aria-live="polite" className="flex min-h-48 flex-col gap-3">
            <p className="text-muted-foreground">Example · {title}</p>
            <p className="font-serif text-2xl leading-snug sm:text-3xl">{text}</p>
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-4">
          <p className="me-2 font-semibold">{tools}</p>
          <p className="font-serif text-lg tabular-nums">
            {at + 1} <span className="text-muted-foreground">/ {CASES.length}</span>
          </p>
          <div className="flex gap-2">
            <Button variant="secondary" size="icon" aria-label="Previous example" onClick={() => go(-1)}>
              <ArrowLeft aria-hidden="true" className="rtl:rotate-180" />
            </Button>
            <Button variant="secondary" size="icon" aria-label="Next example" onClick={() => go(1)}>
              <ArrowRight aria-hidden="true" className="rtl:rotate-180" />
            </Button>
          </div>
        </div>
      </div>
      <div aria-hidden="true" className="grid aspect-square w-full max-w-md place-items-center justify-self-center rounded-panel bg-cream">
        <IconChip icon={Icon} className="size-32 rounded-panel bg-blush shadow-2xl [&_svg]:size-14" />
      </div>
    </div>
  );
}
