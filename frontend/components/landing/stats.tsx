import { Section, h2, lead } from "./primitives";

const STATS = [
  { value: "8", label: "tools for an open PDF", note: "Convert, compress, organize, split, merge, protect, sign, watermark" },
  { value: "6", label: "formats to convert a PDF to", note: "Word, Excel, PowerPoint, HTML, JPG, PNG" },
  { value: "25 MB", label: "per file", note: "The largest file you can add" },
  { value: "No account", label: "for all eight tools and PDF to Word", note: "Every other conversion asks you to sign in" },
];

export function Stats() {
  return (
    <Section labelledBy="stats-heading" className="flex flex-col gap-10">
      <div className="flex max-w-3xl flex-col gap-4">
        <h2 id="stats-heading" className={h2}>
          Small jobs, without the detour.
        </h2>
        <p className={lead}>
          A form to sign, three scans to join, a table to get back into a spreadsheet. Open the PDF, pick a tool on the left and take the new file
          with you.
        </p>
      </div>
      <ul className="grid gap-8 sm:grid-cols-2 lg:grid-cols-4">
        {STATS.map(({ value, label, note }) => (
          <li key={label} className="flex flex-col gap-1 border-t pt-6">
            <p className="font-serif text-4xl font-medium">{value}</p>
            <p className="text-base">{label}</p>
            <p className="text-muted-foreground">{note}</p>
          </li>
        ))}
      </ul>
    </Section>
  );
}
