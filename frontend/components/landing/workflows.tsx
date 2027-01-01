import { FileImage, FileSpreadsheet, Lock, Merge, Signature, Table, type LucideIcon } from "lucide-react";
import Link from "next/link";
import { IconChip } from "@/components/ui/icon-chip";
import { APP_HOME } from "@/lib/files";
import { Section, SectionHeader } from "./primitives";

const WORKFLOWS: readonly { title: string; meta: string; text: string; icons: LucideIcon[]; art: string }[] = [
  {
    title: "Photos to one PDF",
    meta: "Convert · Merge · Sign in needed",
    text: "Add JPG or PNG photos of receipts, each becomes a PDF, then merge them in the order you want.",
    icons: [FileImage, Merge],
    art: "bg-linear-to-br from-blush to-blush-deep",
  },
  {
    title: "Sign a form and lock it",
    meta: "Sign · Protect · No account",
    text: "Draw your signature, place it on the page, then give the signed copy a password to open.",
    icons: [Signature, Lock],
    art: "bg-linear-to-br from-brand to-sunken",
  },
  {
    title: "A table back in a sheet",
    meta: "Convert · Sign in needed",
    text: "Turn a PDF into an Excel workbook, a sheet for each page. The cells are guessed, so check them.",
    icons: [Table, FileSpreadsheet],
    art: "bg-cream",
  },
];

export function Workflows() {
  return (
    <Section id="workflows" tone="raised" labelledBy="workflows-heading">
      <SectionHeader id="workflows-heading" title="Three things to try." href={APP_HOME} link="Open the app" />
      <ul className="grid gap-8 md:grid-cols-3">
        {WORKFLOWS.map(({ title, meta, text, icons, art }) => (
          <li key={title} className="flex flex-col gap-3">
            <div aria-hidden="true" className={`flex aspect-[4/3] items-center justify-center gap-4 rounded-panel border md:aspect-[4/5] ${art}`}>
              {icons.map((Icon, i) => (
                <IconChip key={i} icon={Icon} className="size-16 rounded-tile shadow-2xl ring-1 ring-cream-foreground/10 [&_svg]:size-7" />
              ))}
            </div>
            <p className="pt-2 text-muted-foreground">{meta}</p>
            <h3 className="text-2xl font-medium">
              <Link href={APP_HOME} className="rounded-xs underline decoration-input underline-offset-6 outline-none hover:decoration-foreground focus-visible:ring-3 focus-visible:ring-ring">
                {title}
              </Link>
            </h3>
            <p className="text-muted-foreground">{text}</p>
          </li>
        ))}
      </ul>
    </Section>
  );
}
