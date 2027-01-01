import { ArrowLeftRight, FileSpreadsheet, FileText, FileType, LayoutGrid, Lock, Merge, Presentation, Shrink, Signature } from "lucide-react";
import { IconChip } from "@/components/ui/icon-chip";
import { cn } from "@/lib/utils";
import { PinkFrame, TextLines } from "./primitives";

const TOOLS = [
  { label: "Convert", icon: ArrowLeftRight },
  { label: "Compress", icon: Shrink },
  { label: "Organize", icon: LayoutGrid },
  { label: "Merge", icon: Merge },
  { label: "Protect", icon: Lock },
  { label: "Sign", icon: Signature },
];

const FORMATS = [
  { label: "Word document", icon: FileType },
  { label: "Excel workbook", icon: FileSpreadsheet },
  { label: "PowerPoint slides", icon: Presentation },
];

/** A drawing of the app with a PDF open, in a pink frame. It is a picture: nothing in it works. */
export function ProductMock() {
  return (
    <PinkFrame className="p-3 sm:p-8">
      <div role="img" aria-label="The tiny-pdf app with a PDF open and the Convert panel beside it" className="rounded-panel ring-4 ring-cream-foreground/30 sm:ring-8">
        <div aria-hidden="true" className="overflow-hidden rounded-panel bg-muted text-xs text-foreground">
          <div className="flex items-center gap-2 border-b p-3">
            <IconChip icon={FileText} className="size-6" />
            <span className="font-semibold">report.pdf</span>
            <span className="text-muted-foreground">· Guest</span>
            <span className="ms-auto rounded-pill border px-3 py-1">Download</span>
          </div>
          <div className="grid md:grid-cols-[11rem_minmax(0,1fr)_15rem]">
            <div className="flex flex-col gap-1 border-e p-3 max-md:hidden">
              <span className="px-2 pb-1 font-semibold text-muted-foreground">Tools</span>
              {TOOLS.map(({ label, icon: Icon }, i) => (
                <span key={label} className={cn("flex items-center gap-2 rounded-tile p-2", i === 0 ? "bg-sunken font-semibold" : "text-muted-foreground")}>
                  <Icon className={cn("size-3.5", i === 0 && "text-ring")} />
                  {label}
                </span>
              ))}
            </div>
            <div className="canvas flex justify-center p-5 sm:p-8">
              <div className="flex aspect-[3/4] w-full max-w-72 flex-col gap-4 rounded-xs bg-paper p-5 text-cream-foreground shadow-2xl">
                <span className="font-serif text-lg font-semibold">Quarterly report</span>
                <TextLines widths={["100%", "92%", "96%", "60%"]} />
                <span className="h-20 rounded-icon bg-blush" />
                <TextLines widths={["94%", "100%", "88%", "40%"]} />
              </div>
            </div>
            <div className="flex flex-col gap-2 border-s p-3 max-md:hidden">
              <span className="font-serif text-base font-medium">Convert</span>
              {FORMATS.map(({ label, icon }, i) => (
                <span key={label} className={cn("flex items-center gap-2 rounded-tile border bg-card p-2", i === 0 && "border-brand bg-accent")}>
                  <IconChip icon={icon} className="size-7" />
                  {label}
                </span>
              ))}
              <span className="mt-1 rounded-pill bg-primary py-2 text-center font-semibold text-primary-foreground">Convert</span>
            </div>
          </div>
        </div>
      </div>
    </PinkFrame>
  );
}
