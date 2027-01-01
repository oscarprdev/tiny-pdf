import { FilePlus2, PanelTop, ShieldAlert, UserRound } from "lucide-react";
import { IconChip } from "@/components/ui/icon-chip";
import { PinkFrame, Section, Shot, h2, lead } from "./primitives";
import original from "./shots/page-original.webp";
import watermarked from "./shots/page-watermarked.webp";

const POINTS = [
  { icon: FilePlus2, title: "Tools never change your PDF", text: "What a tool makes is always a new file." },
  { icon: PanelTop, title: "Pick up where you left off", text: "Files you open stay as tabs until you close them or sign in or out." },
  { icon: UserRound, title: "Your own space when signed in", text: "Each account only reaches its own files." },
  { icon: ShieldAlert, title: "Signed PDFs get a warning", text: "The app asks before making a copy that would break its signature." },
];

const name = "w-fit rounded-pill bg-cream-foreground px-3 py-1 text-xs whitespace-nowrap text-cream";

export function Originals() {
  return (
    <Section labelledBy="originals-heading" className="grid gap-10 lg:grid-cols-2 lg:gap-14">
      <PinkFrame className="grid place-items-center px-5 py-10 sm:px-10">
        {/* Both in one cell: the untouched PDF behind, the copy a tool made in front. */}
        <div className="grid w-full max-w-md">
          <figure className="flex w-2/3 -rotate-3 flex-col items-start gap-3 self-start [grid-area:1/1]">
            <figcaption className={name}>Rental-agreement.pdf</figcaption>
            <Shot shot={original} alt="The first page of a made-up rental agreement, as it was" className="shadow-xl" />
          </figure>
          <figure className="relative mt-16 flex w-2/3 flex-col items-end gap-3 justify-self-end [grid-area:1/1] sm:mt-20">
            <Shot shot={watermarked} alt="A copy of that page with a “Draft” watermark across it" className="shadow-2xl" />
            <figcaption className={name}>Rental-agreement-watermarked.pdf</figcaption>
          </figure>
        </div>
      </PinkFrame>
      <div className="flex flex-col justify-center gap-6">
        <h2 id="originals-heading" className={h2}>
          The original stays put.
        </h2>
        <p className={lead}>You can try a tool without worrying about the file. If the result isn’t right, delete it and run the tool again.</p>
        <ul className="divide-y">
          {POINTS.map(({ icon, title, text }) => (
            <li key={title} className="flex items-center gap-4 py-3">
              <IconChip icon={icon} className="size-8" />
              <div>
                <p className="font-semibold">{title}</p>
                <p className="text-muted-foreground">{text}</p>
              </div>
            </li>
          ))}
        </ul>
      </div>
    </Section>
  );
}
