import { Section, SectionHeader, Shot } from "./primitives";
import merge from "./shots/crop-merge.webp";
import signature from "./shots/crop-signature.webp";
import table from "./shots/crop-table.webp";

const WORKFLOWS = [
  {
    title: "Photos to one PDF",
    meta: "Convert · Merge · Sign in needed",
    steps: [
      "Sign in and add your JPG or PNG photos on the Overview. Each becomes a PDF.",
      "Open the first, choose Merge and tick the others in order.",
    ],
    shot: merge,
    alt: "The Merge panel with two receipts ticked in order",
    art: "bg-linear-to-br from-blush to-blush-deep",
  },
  {
    title: "Sign a form and lock it",
    meta: "Sign · Protect · No account",
    steps: [
      "Open the form, choose Sign, draw your signature and drag it into place.",
      "Open the signed copy, choose Protect and set a password to open it.",
    ],
    shot: signature,
    alt: "A drawn signature on the tenant’s line of a made-up rental agreement",
    art: "bg-linear-to-br from-brand to-sunken",
  },
  {
    title: "A table back in a sheet",
    meta: "Convert · Sign in needed",
    steps: [
      "Open the PDF, choose Convert and pick Excel workbook.",
      "You get a sheet for each page with text. The cells are guessed, so check them.",
    ],
    shot: table,
    alt: "A PDF page with a table of sales by product line",
    art: "bg-cream",
  },
];

export function Workflows() {
  return (
    <Section id="workflows" tone="raised" labelledBy="workflows-heading">
      <SectionHeader id="workflows-heading" title="Three things to try." />
      <ul className="grid gap-10 md:grid-cols-3 md:gap-8">
        {WORKFLOWS.map(({ title, meta, steps, shot, alt, art }) => (
          <li key={title} className="flex flex-col gap-3">
            {/* The picture runs off the bottom of its colored back. */}
            <div className={`aspect-[4/3] overflow-hidden rounded-panel border px-6 pt-6 ${art}`}>
              <Shot shot={shot} alt={alt} className="h-full rounded-t-tile object-cover object-top shadow-2xl" />
            </div>
            <p className="pt-2 text-muted-foreground">{meta}</p>
            <h3 className="text-2xl font-medium">{title}</h3>
            <ol className="flex list-decimal flex-col gap-2 ps-5 text-muted-foreground marker:text-foreground">
              {steps.map((step) => (
                <li key={step} className="ps-1">
                  {step}
                </li>
              ))}
            </ol>
          </li>
        ))}
      </ul>
    </Section>
  );
}
