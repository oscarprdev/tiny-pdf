import { HardDrive, ShieldCheck, UserRound } from "lucide-react";
import { APP_HOME } from "@/lib/files";
import { PillLink, Section, lead } from "./primitives";
import { ProductMock } from "./product-mock";

const TRUST = [UserRound, HardDrive, ShieldCheck];

export function Hero() {
  return (
    <Section labelledBy="hero-heading" className="flex flex-col gap-8 pt-12 lg:pt-24">
      <div className="grid items-end gap-6 lg:grid-cols-[3fr_2fr] lg:gap-12">
        <h1 id="hero-heading" className="text-4xl leading-[1.08] font-medium sm:text-6xl xl:text-7xl">
          Your PDFs, sorted in one small place
        </h1>
        <p className={lead}>
          Read a PDF, convert it, reorder its pages, merge, compress, protect, sign and watermark it. What a tool makes is a new file, so the one
          you started with stays as it was.
        </p>
      </div>
      <div className="flex flex-wrap items-center justify-between gap-6 border-t pt-8">
        <div className="flex flex-wrap gap-3">
          <PillLink href={APP_HOME}>Open tiny-pdf</PillLink>
          <a
            href="#tools"
            className="inline-flex h-12 items-center rounded-pill border border-input px-6 font-semibold outline-none transition-colors hover:bg-accent focus-visible:ring-3 focus-visible:ring-ring"
          >
            See the tools
          </a>
        </div>
        <div className="flex items-center gap-3">
          <div aria-hidden="true" className="flex -space-x-2 rtl:space-x-reverse">
            {TRUST.map((Icon, i) => (
              <span key={i} className="grid size-9 place-items-center rounded-full border-2 border-background bg-blush text-cream-foreground">
                <Icon className="size-4" />
              </span>
            ))}
          </div>
          <div>
            <p className="font-semibold">No account needed to start</p>
            <p className="text-muted-foreground">Guest files are kept in your browser</p>
          </div>
        </div>
      </div>
      <ProductMock />
    </Section>
  );
}
