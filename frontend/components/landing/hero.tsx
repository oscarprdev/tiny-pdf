import { APP_HOME } from "@/lib/files";
import { PillLink, PinkFrame, Section, Shot, lead } from "./primitives";
import appMobile from "./shots/app-mobile.webp";
import app from "./shots/app.webp";

export function Hero() {
  return (
    <Section labelledBy="hero-heading" className="flex flex-col gap-8 pt-12 lg:pt-14">
      <div className="grid items-end gap-6 lg:grid-cols-[3fr_2fr] lg:gap-12">
        <h1 id="hero-heading" className="text-4xl leading-[1.08] font-medium sm:text-6xl xl:text-7xl">
          Convert, sign and organize your PDFs
        </h1>
        <p className={lead}>
          Open a PDF and convert, compress, reorder, split, merge, protect, sign or watermark it. What a tool makes is a new file, and the
          original stays as it was.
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
        <div>
          <p className="font-semibold">No account needed to start</p>
          <p className="text-muted-foreground">Guest files are kept in your browser</p>
        </div>
      </div>
      <PinkFrame className="p-3 sm:p-8">
        <div className="overflow-hidden rounded-panel ring-4 ring-cream-foreground/30 sm:ring-8">
          {/* The desktop screen can't be read on a phone, so a phone gets the phone layout. */}
          <picture>
            <source media="(max-width: 639px)" srcSet={appMobile.src} width={appMobile.width} height={appMobile.height} />
            <Shot shot={app} alt="The tiny-pdf app with a quarterly report open and its tools in the sidebar" loading="eager" fetchPriority="high" />
          </picture>
        </div>
      </PinkFrame>
    </Section>
  );
}
