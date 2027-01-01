import { FilePlus2, PanelTop, ShieldAlert, UserRound } from "lucide-react";
import { IconChip } from "@/components/ui/icon-chip";
import { APP_HOME } from "@/lib/files";
import { PillLink, PinkFrame, Section, TextLines, h2, lead } from "./primitives";

const POINTS = [
  { icon: FilePlus2, title: "Tools never change your PDF", text: "What a tool makes is always a new file." },
  { icon: PanelTop, title: "Pick up where you left off", text: "Files you open stay as tabs in your browser between visits." },
  { icon: UserRound, title: "Your own space when signed in", text: "Each account only reaches its own files." },
  { icon: ShieldAlert, title: "Signed PDFs get a warning", text: "The app asks before making something that would lose a signature." },
];

export function Originals() {
  return (
    <Section labelledBy="originals-heading" className="grid gap-10 lg:grid-cols-2 lg:gap-14">
      <PinkFrame className="grid min-h-80 place-items-center p-8">
        <div aria-hidden="true" className="relative w-full max-w-72">
          <div className="absolute inset-0 -rotate-6 rounded-xs bg-paper/60" />
          <div className="relative flex aspect-[3/4] flex-col gap-4 rounded-xs bg-paper p-6 shadow-2xl">
            <span className="font-serif text-lg font-semibold">Agreement</span>
            <TextLines widths={["100%", "90%", "96%", "70%"]} />
            <TextLines widths={["95%", "100%", "50%"]} />
            <span className="absolute inset-0 grid place-items-center font-serif text-6xl font-semibold text-brand/20 -rotate-45">Draft</span>
            <div className="relative mt-auto border border-brand p-2">
              <svg viewBox="0 0 160 40" className="w-full fill-none stroke-cream-foreground stroke-2">
                <path d="M6 30C18 8 30 6 28 20S20 38 40 22s14-12 16 0 10 8 22-6 8 14 22 6 22-16 20-2 14 8 34-4" />
              </svg>
              {["-top-1 -start-1", "-top-1 -end-1", "-bottom-1 -start-1", "-bottom-1 -end-1"].map((corner) => (
                <span key={corner} className={`absolute size-2 border border-brand bg-paper ${corner}`} />
              ))}
            </div>
          </div>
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
        <PillLink href={APP_HOME} variant="outlined">
          Open tiny-pdf
        </PillLink>
      </div>
    </Section>
  );
}
