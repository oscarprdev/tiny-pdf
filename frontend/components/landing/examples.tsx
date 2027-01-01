import { Section, SectionHeader } from "./primitives";

// Jobs the tools are for, not things anyone said.
const JOBS = [
  {
    job: "A job application",
    text: "Merge a CV, a cover letter and certificates into one PDF, then try Compress to make it lighter to send.",
    tools: "Merge · Compress",
  },
  { job: "A rental contract", text: "Draw your signature on the last page and send the signed copy. The unsigned one stays untouched.", tools: "Sign" },
  { job: "A draft for review", text: "Stamp “Draft” across every page before sharing it, so nobody mistakes it for the final version.", tools: "Watermark" },
  { job: "Course notes", text: "Split a long reader into one PDF for each chapter by typing page ranges.", tools: "Split" },
  { job: "A talk from a report", text: "Convert a report into slides with editable text, then finish them in your slide editor.", tools: "Convert · Sign in needed" },
];

export function Examples() {
  return (
    <Section id="examples" tone="raised" labelledBy="examples-heading">
      <SectionHeader id="examples-heading" title="Which tool for which job." />
      <ul className="-mt-8 divide-y">
        {JOBS.map(({ job, text, tools }) => (
          <li key={job} className="grid gap-2 py-6 last:pb-0 md:grid-cols-[minmax(0,1fr)_minmax(0,2fr)_minmax(0,1fr)] md:items-baseline md:gap-8">
            <h3 className="text-xl font-medium">{job}</h3>
            <p className="text-base">{text}</p>
            <p className="text-muted-foreground md:text-end">{tools}</p>
          </li>
        ))}
      </ul>
    </Section>
  );
}
