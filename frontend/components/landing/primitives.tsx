import { ArrowRight } from "lucide-react";
import type { StaticImageData } from "next/image";
import Link from "next/link";
import type { ImgHTMLAttributes, ReactNode } from "react";
import { cn } from "@/lib/utils";

const tones = { base: "bg-background", raised: "bg-raised", sunken: "bg-sunken" };

interface SectionProps {
  id?: string;
  tone?: keyof typeof tones;
  labelledBy: string;
  className?: string; // for the box between the rails
  children: ReactNode;
}

/** A band of the page: a divider under it, and the two thin rails at the gutters. */
export function Section({ id, tone = "base", labelledBy, className, children }: SectionProps) {
  return (
    <section id={id} aria-labelledby={labelledBy} className={cn("border-b", tones[tone])}>
      <div className={cn("mx-3 border-x px-4 py-14 sm:mx-6 sm:px-8 lg:mx-8 lg:px-10 lg:py-20", className)}>{children}</div>
    </section>
  );
}

export const h2 = "text-3xl leading-tight font-medium sm:text-4xl lg:text-5xl";
export const lead = "text-base leading-relaxed text-muted-foreground lg:text-lg";

/** A link with a rule under it and an arrow. */
export function TextLink({ href, children }: { href: string; children: ReactNode }) {
  return (
    <Link
      href={href}
      className="inline-flex w-fit items-center gap-2 rounded-xs font-semibold underline decoration-input underline-offset-6 outline-none hover:decoration-foreground focus-visible:ring-3 focus-visible:ring-ring"
    >
      {children}
      <ArrowRight aria-hidden="true" className="size-4 rtl:rotate-180" />
    </Link>
  );
}

/** A heading with a link at its end, over a divider. */
export function SectionHeader({ id, title, note, href, link }: { id: string; title: string; note?: string; href: string; link: string }) {
  return (
    <div className="mb-8 flex flex-wrap items-end justify-between gap-4 border-b pb-6">
      <div className="flex flex-col gap-2">
        <h2 id={id} className={h2}>
          {title}
        </h2>
        {note && <p className="text-muted-foreground">{note}</p>}
      </div>
      <TextLink href={href}>{link}</TextLink>
    </div>
  );
}

const pills = {
  filled: { pill: "bg-primary text-primary-foreground hover:bg-primary/90", dot: "bg-primary-foreground text-primary" },
  outlined: { pill: "border border-input hover:bg-accent", dot: "bg-cream text-cream-foreground" },
};

/** A pill with its arrow in a circle. */
export function PillLink({ href, variant = "filled", children }: { href: string; variant?: keyof typeof pills; children: ReactNode }) {
  return (
    <Link
      href={href}
      className={cn(
        "inline-flex h-12 w-fit shrink-0 items-center gap-3 rounded-pill ps-1.5 pe-6 font-semibold whitespace-nowrap outline-none transition-colors focus-visible:ring-3 focus-visible:ring-ring",
        pills[variant].pill,
      )}
    >
      <span aria-hidden="true" className={cn("grid size-9 place-items-center rounded-full", pills[variant].dot)}>
        <ArrowRight className="size-4 rtl:rotate-180" />
      </span>
      {children}
    </Link>
  );
}

/** The pale pink block the pictures of the page sit on. */
export function PinkFrame({ className, children }: { className?: string; children: ReactNode }) {
  return <div className={cn("overflow-hidden rounded-panel bg-linear-to-b from-blush to-blush-deep text-cream-foreground", className)}>{children}</div>;
}

type ShotProps = Omit<ImgHTMLAttributes<HTMLImageElement>, "src" | "alt"> & {
  shot: StaticImageData;
  alt: string;
};

/**
 * A screenshot of the app. It reserves its space and loads when it gets near,
 * unless told otherwise. A plain <img>: next/image needs a loader of its own in
 * a static export.
 */
export function Shot({ shot, alt, className, ...props }: ShotProps) {
  return (
    <img
      src={shot.src}
      width={shot.width}
      height={shot.height}
      alt={alt}
      loading="lazy"
      decoding="async"
      className={cn("block h-auto w-full outline-1 -outline-offset-1 outline-border", className)}
      {...props}
    />
  );
}

/** Grey bars standing for lines of text, on a white page. */
export function TextLines({ widths, className }: { widths: string[]; className?: string }) {
  return (
    <div className={cn("flex flex-col gap-2", className)}>
      {widths.map((width, i) => (
        <span key={i} className="h-1.5 rounded-pill bg-cream-foreground/15" style={{ width }} />
      ))}
    </div>
  );
}
