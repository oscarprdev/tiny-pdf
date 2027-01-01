import { FileUp, Share2, UserRound, Wrench } from "lucide-react";
import { IconChip } from "@/components/ui/icon-chip";
import { Section, h2, lead } from "./primitives";

const STATS = [
  { icon: Wrench, value: "8", label: "tools for an open PDF", note: "Convert, compress, organize, split, merge, protect, sign, watermark" },
  { icon: Share2, value: "6", label: "formats to convert a PDF to", note: "Word, Excel, PowerPoint, HTML, JPG, PNG" },
  { icon: FileUp, value: "25 MB", label: "per upload", note: "The largest file you can send" },
  { icon: UserRound, value: "0", label: "sign-ups before your first PDF", note: "Some conversions ask you to sign in" },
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
        {STATS.map(({ icon, value, label, note }) => (
          <li key={label} className="flex flex-col items-start gap-2 border-t pt-6">
            <IconChip icon={icon} className="size-8" />
            <p className="font-serif text-4xl font-medium">{value}</p>
            <p className="text-base">{label}</p>
            <p className="text-xs text-muted-foreground">{note}</p>
          </li>
        ))}
      </ul>
    </Section>
  );
}
